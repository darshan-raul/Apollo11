package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
)

const (
	reset  = "\033[0m"
	bold   = "\033[1m"
	dim    = "\033[2m"
	red    = "\033[31m"
	green  = "\033[32m"
	yellow = "\033[33m"
	cyan   = "\033[36m"
	violet = "\033[35m"
)

func colorEnabled() bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func paint(code, text string) string {
	if !colorEnabled() {
		return text
	}
	return code + text + reset
}

// Header prints a bold section banner.
func Header(w io.Writer, title string) {
	fmt.Fprintf(w, "\n%s\n", paint(bold+violet, "◆ "+title))
}

// Subtext prints muted informational copy.
func Subtext(w io.Writer, msg string) {
	fmt.Fprintf(w, "%s\n", paint(dim, msg))
}

// OK prints a green check line.
func OK(w io.Writer, label, detail string) {
	if detail != "" {
		fmt.Fprintf(w, "  %s %-22s %s\n", paint(green, "✓"), label, paint(dim, detail))
		return
	}
	fmt.Fprintf(w, "  %s %s\n", paint(green, "✓"), label)
}

// Warn prints an amber warning line with optional hint.
func Warn(w io.Writer, label, detail, hint string) {
	fmt.Fprintf(w, "  %s %-22s %s\n", paint(yellow, "⚠"), label, paint(yellow, detail))
	if hint != "" {
		fmt.Fprintf(w, "    %s %s\n", paint(dim, "fix:"), hint)
	}
}

// Fail prints a red error line with optional fix hint.
func Fail(w io.Writer, label, detail, hint string) {
	fmt.Fprintf(w, "  %s %-22s %s\n", paint(red, "✗"), label, paint(red, detail))
	if hint != "" {
		fmt.Fprintf(w, "    %s %s\n", paint(dim, "fix:"), hint)
	}
}

// Badge renders a highlighted inline label.
func Badge(text string) string {
	return paint(bold+cyan, text)
}

// PrintTable writes tab-aligned rows cleanly.
func PrintTable(w io.Writer, headers []string, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	if len(headers) > 0 {
		upper := make([]string, len(headers))
		for i, h := range headers {
			upper[i] = strings.ToUpper(h)
		}
		fmt.Fprintln(tw, paint(bold+dim, strings.Join(upper, "\t")))
	}
	for _, row := range rows {
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
	_ = tw.Flush()
}
