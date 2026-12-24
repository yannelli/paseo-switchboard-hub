package console

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var (
	accent = lipgloss.NewStyle().Foreground(lipgloss.Color("#21B6B0")).Bold(true)
	muted  = lipgloss.NewStyle().Foreground(lipgloss.Color("#8695AB"))
	warn   = lipgloss.NewStyle().Foreground(lipgloss.Color("#EA944C")).Bold(true)
	bold   = lipgloss.NewStyle().Bold(true)
	badge  = lipgloss.NewStyle().Background(lipgloss.Color("#21B6B0")).Foreground(lipgloss.Color("#071F2E")).Bold(true)
)

// Device metadata, audit entries and errors are untrusted terminal input.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s)
}

type screen struct{ width, height int }

func (s screen) small() bool { return s.width < 44 || s.height < 16 }
func (s screen) cols() int   { return max(1, min(96, s.width-4)) }

func fullView(text string) tea.View {
	v := tea.NewView(text)
	v.AltScreen = true
	return v
}

func (s screen) frame(title, body, status, keys string) tea.View {
	if s.small() {
		return fullView("Resize to 44 × 16 or larger. Ctrl+C exits.")
	}
	w := s.cols()
	rule := muted.Render(strings.Repeat("─", w))
	header := badge.Render(" SWITCHBOARD ") + "  " + bold.Render(title)
	footer := lipgloss.Wrap(keys, w, "")
	h := s.height - 5 - lipgloss.Height(footer)
	panel := lipgloss.NewStyle().Height(h).MaxHeight(h).MaxWidth(w).Render(body)
	content := strings.Join([]string{header, rule, "", panel, status, rule, footer}, "\n")
	return fullView(lipgloss.NewStyle().MaxWidth(w).Render(content))
}

func option(selected bool, label string) string {
	if selected {
		return accent.Render("▸ " + label)
	}
	return "  " + label
}

type field struct {
	text []rune
	pos  int
}

func input(s string) field {
	r := []rune(clean(s))
	return field{r, len(r)}
}

func (f *field) edit(msg tea.Msg) {
	var text string
	switch k := msg.(type) {
	case tea.PasteMsg:
		text = k.Content
	case tea.KeyPressMsg:
		switch k.String() {
		case "ctrl+u":
			*f = field{}
		case "home", "ctrl+a":
			f.pos = 0
		case "end", "ctrl+e":
			f.pos = len(f.text)
		case "left":
			f.pos = max(0, f.pos-1)
		case "right":
			f.pos = min(len(f.text), f.pos+1)
		case "backspace":
			if f.pos > 0 {
				f.pos--
				f.text = append(f.text[:f.pos], f.text[f.pos+1:]...)
			}
		case "delete":
			if f.pos < len(f.text) {
				f.text = append(f.text[:f.pos], f.text[f.pos+1:]...)
			}
		default:
			text = k.Text
		}
	}
	if text != "" {
		r := []rune(clean(text))
		f.text = append(f.text[:f.pos], append(r, f.text[f.pos:]...)...)
		f.pos += len(r)
	}
}

func (f field) render(width int) string {
	left := string(f.text[:f.pos])
	if lipgloss.Width(left) > width-4 {
		lines := strings.Split(lipgloss.Wrap(left, width-5, ""), "\n")
		left = "…" + lines[len(lines)-1]
	}
	return accent.Render("› ") + left + accent.Render("▏") + string(f.text[f.pos:])
}
