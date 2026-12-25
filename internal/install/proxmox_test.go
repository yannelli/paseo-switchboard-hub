package install

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const (
	template = "local:vztmpl/debian-13-standard_13.1-2_" + runtime.GOARCH + ".tar.zst"
	ctConfig = "hostname: switchboard-105\nostype: debian\ntags: home;switchboard-hub\nunprivileged: 1"
)

func mockPVE(c *exec.Cmd) (string, error) {
	switch strings.Join(c.Args, " ") {
	case "pveversion":
		return "pve-manager/9.0.1", nil
	case "pvesh get /cluster/nextid --vmid 105":
		return "105", nil
	case "pvesm list local --content vztmpl":
		return template + " tzst vztmpl 12345", nil
	case "pvesm status --content rootdir":
		return "local-lvm lvmthin active 20000000\nlocal-zfs zfspool inactive 0", nil
	case "ip -j -d link show dev vmbr0":
		return `[{"ifname":"vmbr0","linkinfo":{"info_kind":"bridge"}}]`, nil
	case "pct config 105 --current 1":
		return ctConfig, nil
	case "pct status 105":
		return "status: running", nil
	case "pct exec 105 --keep-env 0 -- cat " + guestUnit:
		return unit, nil
	}
	return "", nil
}

func TestProxmoxHostGate(t *testing.T) {
	f := testWizard(t, "1", "3", "105")
	if err := f.start(); err == nil {
		t.Fatal("accepted a non-Proxmox host")
	}
	if runtime.GOOS == "linux" {
		f.expect(t, "pveversion")
	} else {
		f.expect(t)
	}
}

func TestDeployGuest(t *testing.T) {
	f := testWizard(t, "105", template, "", "", "", origin, "2", "y")
	var pushed string
	f.respond = func(c *exec.Cmd) (string, error) {
		if c.Args[0] == "pct" && c.Args[1] == "push" && c.Args[4] == guestUnit {
			data, err := os.ReadFile(c.Args[3])
			if err != nil {
				t.Fatal(err)
			}
			pushed = string(data)
		}
		return mockPVE(c)
	}
	if err := f.lxc(false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"User=switchboard", "Group=switchboard", "SWITCHBOARD_DATA=/var/lib/switchboard", "UMask=0077", "ExecStart=/usr/local/bin/switchboard serve"} {
		if !strings.Contains(pushed, want) {
			t.Errorf("missing service setting %s", want)
		}
	}
	all := strings.Join(f.calls, "\n")
	for _, want := range []string{
		"pct create 105 " + template + " --hostname switchboard-105 --tags switchboard-hub",
		"--unprivileged 1", "--rootfs local-lvm:8 --net0 name=eth0,bridge=vmbr0,ip=dhcp", "--onboot 1 --start 1",
		"pct push 105 " + f.exe + " /usr/local/bin/switchboard --perms 0755",
		"mkdir -m 0700 /var/lib/switchboard", "chown switchboard:switchboard /var/lib/switchboard",
		"runuser -u switchboard -- env --chdir=" + guestData,
		guestBinary + " setup --url " + origin + " --listen 127.0.0.1:8787 --strict=true",
		"systemctl enable --now switchboard.service", "systemctl is-active switchboard.service",
		"env --chdir=/root HOME=/root " + guestBinary + " edge " + origin + " http://127.0.0.1:8787",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in %s", want, all)
		}
	}
	for _, bad := range []string{" destroy ", " --force", "nesting", "docker ", "ssh ", "sh -c"} {
		if strings.Contains(all, bad) {
			t.Errorf("unexpected %q in %s", bad, all)
		}
	}
}

func TestRefuseGuestCreation(t *testing.T) {
	for _, args := range [][]string{
		{"99"}, {"--force"}, {"0105"}, {"106"}, {"105", "local:vztmpl/other.tar.zst"},
		{"105", strings.Replace(template, "13.1", "13.2", 1)},
		{"105", template, "local-zfs"}, {"105", template, "local-lvm:20"},
		{"105", template, "", "vmbr0,tag=2"}, {"105", template, "", "vmbr1"},
		{"105", template, "", "", "", "https://hub.example.com/evil"},
	} {
		f := testWizard(t, args...)
		f.respond = mockPVE
		if err := f.lxc(false); err == nil || strings.Contains(strings.Join(f.calls, "\n"), "pct create") {
			t.Errorf("accepted %q; err=%v commands=%q", args, err, f.calls)
		}
	}
	f := testWizard(t, "105", template, "", "", "", origin, "", "n")
	f.respond = mockPVE
	if err := f.lxc(false); err != nil || strings.Contains(strings.Join(f.calls, "\n"), "pct create") {
		t.Fatalf("canceled creation: err=%v commands=%q", err, f.calls)
	}
}

func TestGuestCreationRace(t *testing.T) {
	f := testWizard(t, "105", template, "", "", "", origin, "", "yes")
	taken := errors.New("CT exists")
	f.respond = func(c *exec.Cmd) (string, error) {
		if slices.Contains(c.Args, "create") {
			return "", taken
		}
		return mockPVE(c)
	}
	if err := f.lxc(false); !errors.Is(err, taken) || !strings.HasPrefix(f.calls[len(f.calls)-1], "pct create ") {
		t.Fatalf("should stop after failed creation; err=%v commands=%q", err, f.calls)
	}
}

func TestGuestManagement(t *testing.T) {
	for i, want := range []string{"switchboard manage", "switchboard status", "switchboard backup", "systemctl start switchboard.service", "systemctl stop switchboard.service", "systemctl restart switchboard.service"} {
		f := testWizard(t, "105", string(rune('1'+i)))
		f.respond = mockPVE
		if err := f.lxc(true); err != nil {
			t.Fatal(err)
		}
		last := f.calls[len(f.calls)-1]
		if !strings.HasSuffix(last, want) || i < 3 && !strings.Contains(last, "runuser -u switchboard") {
			t.Errorf("unexpected action: %s", last)
		}
	}
}

func TestStartStoppedGuest(t *testing.T) {
	f := testWizard(t, "105", "4")
	f.respond = func(c *exec.Cmd) (string, error) {
		if slices.Contains(c.Args, "status") {
			return "status: stopped", nil
		}
		return mockPVE(c)
	}
	if err := f.lxc(true); err != nil {
		t.Fatal(err)
	}
	f.expect(t, "pct list", "pct config 105 --current 1", "pct status 105", "pct start 105",
		"pct exec 105 --keep-env 0 -- cat "+guestUnit, "pct exec 105 --keep-env 0 -- systemctl start switchboard.service")
}

func TestRejectOtherGuests(t *testing.T) {
	for _, bad := range []string{"switchboard-105", "ostype: debian", "switchboard-hub", "unprivileged: 1", "User=switchboard"} {
		f := testWizard(t, "105", "5")
		f.respond = func(c *exec.Cmd) (string, error) {
			result, err := mockPVE(c)
			return strings.ReplaceAll(result, bad, "unrelated"), err
		}
		if err := f.lxc(true); err == nil || strings.Contains(strings.Join(f.calls, "\n"), "systemctl") {
			t.Fatalf("should reject changed %s; err=%v commands=%q", bad, err, f.calls)
		}
	}
}
