package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

var (
	guestID   = regexp.MustCompile(`^[1-9][0-9]{2,8}$`)
	storageID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]*$`)
	bridgeID  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,14}$`)
	debian    = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_.-]*):vztmpl/debian-[0-9]+-standard_[a-zA-Z0-9.+~-]+_(amd64|arm64)\.tar\.(zst|gz|xz)$`)
)

type guest struct {
	*wizard
	id string
}

func (w *wizard) proxmox(manage bool) error {
	if runtime.GOOS != "linux" {
		return errors.New("run this on the local Proxmox VE host as root")
	}
	version, err := w.output("pveversion")
	if err != nil || !strings.HasPrefix(version, "pve-manager/") {
		return errors.Join(errors.New("run this on the local Proxmox VE host as root"), err)
	}
	return w.lxc(manage)
}

func (w *wizard) lxc(manage bool) error {
	if err := w.exec("pct", "list"); err != nil {
		return err
	}
	id, err := w.ask("Container ID (100–999999999)", "")
	if err != nil {
		return err
	}
	if !guestID.MatchString(id) {
		return errors.New("use a numeric Proxmox container ID from 100 to 999999999")
	}
	g := guest{wizard: w, id: id}
	if manage {
		return g.manage()
	}
	available, err := w.output("pvesh", "get", "/cluster/nextid", "--vmid", id)
	if err != nil {
		return err
	}
	if available != id {
		return fmt.Errorf("could not verify that ID %s is unused", id)
	}
	template, err := w.ask("Downloaded Debian standard template (storage:vztmpl/filename.tar.zst)", "")
	if err != nil {
		return err
	}
	match := debian.FindStringSubmatch(template)
	if match == nil || match[2] != runtime.GOARCH {
		return fmt.Errorf("choose a Debian standard %s template from pvesm list STORAGE --content vztmpl", runtime.GOARCH)
	}
	templates, err := w.output("pvesm", "list", match[1], "--content", "vztmpl")
	if err != nil {
		return err
	}
	if !hasRow(templates, template, "vztmpl") {
		return errors.New("template not found in the selected storage")
	}
	pools, err := w.output("pvesm", "status", "--content", "rootdir")
	if err != nil {
		return err
	}
	fmt.Fprintln(w.out, pools)
	storage, err := w.ask("Root disk storage", "local-lvm")
	if err != nil {
		return err
	}
	if !storageID.MatchString(storage) || !hasRow(pools, storage, "active") {
		return errors.New("choose active storage for container root disks")
	}
	bridge, err := w.ask("Linux bridge with DHCP", "vmbr0")
	if err != nil {
		return err
	}
	if !bridgeID.MatchString(bridge) {
		return errors.New("invalid bridge name")
	}
	raw, err := w.output("ip", "-j", "-d", "link", "show", "dev", bridge)
	if err != nil {
		return err
	}
	var links []struct {
		Ifname   string
		LinkInfo struct {
			Kind string `json:"info_kind"`
		}
	}
	if err = json.Unmarshal([]byte(raw), &links); err != nil {
		return fmt.Errorf("read bridge: %w", err)
	}
	if len(links) != 1 || links[0].Ifname != bridge || links[0].LinkInfo.Kind != "bridge" {
		return fmt.Errorf("%s is not a local Linux bridge", bridge)
	}
	binary := filepath.Join(w.root, "dist", "linux-"+runtime.GOARCH, "switchboard")
	info, err := os.Lstat(binary)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("expected a bundled Linux binary at %s", binary)
	}
	input, err := w.ask("Guest listen IP:port", guestListen)
	if err != nil {
		return err
	}
	bind, port, err := composeListen(input)
	if err != nil {
		return err
	}
	listen := bind + ":" + port
	origin, err := w.origin(guestUpstream)
	if err != nil {
		return err
	}
	access, err := w.access()
	if err != nil {
		return err
	}
	fmt.Fprintf(w.out, "New unprivileged Debian CT %s: %s\n2 cores, 1024 MiB RAM, 8 GiB on %s, DHCP on %s, start on boot.\n%s → %s inside the guest.\n", id, template, storage, bridge, origin, listen)
	if ok, err := w.confirm("Create CT " + id + " and enable Switchboard?"); err != nil || !ok {
		return err
	}
	if err = w.exec("pct", "create", id, template, "--hostname", "switchboard-"+id, "--tags", "switchboard-hub",
		"--ostype", "debian", "--arch", runtime.GOARCH, "--unprivileged", "1", "--cores", "2", "--memory", "1024",
		"--rootfs", storage+":8", "--net0", "name=eth0,bridge="+bridge+",ip=dhcp", "--onboot", "1", "--start", "1"); err != nil {
		return err
	}
	if err = g.verify(); err != nil {
		return err
	}
	if err = g.deploy(binary, origin, access, listen); err != nil {
		return fmt.Errorf("CT %s was created; inspect it before retrying: %w", id, err)
	}
	w.originURL = origin
	return w.remember("proxmox", id)
}

func hasRow(table, name, kind string) bool {
	for line := range strings.SplitSeq(table, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == name && fields[2] == kind {
			return true
		}
	}
	return false
}

func (g guest) verify() error {
	config, err := g.output("pct", "config", g.id, "--current", "1")
	if err != nil {
		return err
	}
	fields := make(map[string]string)
	for line := range strings.SplitSeq(config, "\n") {
		if name, value, ok := strings.Cut(line, ": "); ok {
			fields[name] = value
		}
	}
	if fields["hostname"] != "switchboard-"+g.id || fields["unprivileged"] != "1" || fields["ostype"] != "debian" ||
		!strings.Contains(";"+fields["tags"]+";", ";switchboard-hub;") {
		return fmt.Errorf("CT %s does not match an unprivileged Switchboard installation", g.id)
	}
	return nil
}
