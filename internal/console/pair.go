package console

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	qrcode "github.com/skip2/go-qrcode"
)

func (m *manager) closePairing() {
	m.page, m.code, m.qr, m.adminCode = devices, "", "", false
}

func (m *manager) showPairing(code string, admin bool) {
	if len(code) != 8 || strings.Trim(code, "0123456789") != "" {
		m.problem = "Invalid pairing code returned."
		return
	}
	m.page, m.code, m.adminCode = pairing, code, admin
	m.expires = time.UnixMilli(m.data.InviteExpires)
	if admin {
		return
	}
	qr, err := qrcode.New(strings.TrimRight(m.data.URL, "/")+"/#pair="+code, qrcode.Medium)
	if err != nil {
		m.problem = clean(err.Error())
		return
	}
	// White modules on black give dark data pixels on a white quiet zone.
	m.qr = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffffff")).Background(lipgloss.Color("#000000")).Render(strings.TrimSuffix(qr.ToSmallString(false), "\n"))
}

func (m *manager) pairView() tea.View {
	remaining := max(0, int(time.Until(m.expires).Seconds()))
	header := badge.Render(" PAIR ") + "  " + bold.Render(m.code) + fmt.Sprintf("   %d:%02d   Esc back", remaining/60, remaining%60)
	if m.adminCode {
		return m.frame("Paseo admin", header+"\n\n"+clean(m.data.URL)+"\n\nEnter this code in Switchboard on a trusted Paseo host.", "", "Esc  back")
	}
	qr := m.qr
	if lipgloss.Width(qr) > m.width || lipgloss.Height(qr) > m.height-3 {
		qr = muted.Render("Enlarge the terminal for the QR code.")
	}
	footer := "Allow all · Connects immediately."
	if m.data.Strict {
		footer = "Strict mode · Approve in Paseo or here."
	}
	if m.problem != "" {
		footer = warn.Render(m.problem)
	}
	plain := lipgloss.NewStyle().MaxWidth(m.width)
	return fullView(header + "\n" + plain.Render(clean(m.data.URL)) + "\n" + qr + "\n" + plain.Render(footer))
}
