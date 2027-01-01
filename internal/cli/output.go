package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}

type column struct {
	header string
	right  bool
}

type table struct {
	w       io.Writer
	columns []column
	rows    [][]string
}

func newTable(w io.Writer, columns ...column) *table {
	return &table{w: w, columns: columns}
}

func left(header string) column {
	return column{header: header}
}

func right(header string) column {
	return column{header: header, right: true}
}

func (t *table) Row(values ...string) {
	sanitized := make([]string, len(values))
	for index, value := range values {
		sanitized[index] = sanitizeText(value)
	}
	t.rows = append(t.rows, sanitized)
}

func (t *table) Flush() error {
	widths := make([]int, len(t.columns))
	hasHeader := false
	for index, column := range t.columns {
		widths[index] = ansi.StringWidth(column.header)
		hasHeader = hasHeader || column.header != ""
	}
	for _, row := range t.rows {
		for index := range t.columns {
			if index < len(row) {
				widths[index] = max(widths[index], ansi.StringWidth(row[index]))
			}
		}
	}
	if hasHeader {
		if err := t.writeRow(columnHeaders(t.columns), widths); err != nil {
			return err
		}
	}
	for _, row := range t.rows {
		if err := t.writeRow(row, widths); err != nil {
			return err
		}
	}
	return nil
}

func (t *table) Blank() error {
	_, err := fmt.Fprintln(t.w)
	return err
}

func (t *table) writeRow(row []string, widths []int) error {
	for index, column := range t.columns {
		value := ""
		if index < len(row) {
			value = row[index]
		}
		padding := widths[index] - ansi.StringWidth(value)
		if column.right && padding > 0 {
			if _, err := io.WriteString(t.w, strings.Repeat(" ", padding)); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(t.w, value); err != nil {
			return err
		}
		if index < len(t.columns)-1 {
			if !column.right && padding > 0 {
				if _, err := io.WriteString(t.w, strings.Repeat(" ", padding)); err != nil {
					return err
				}
			}
			if _, err := io.WriteString(t.w, "  "); err != nil {
				return err
			}
		}
	}
	_, err := io.WriteString(t.w, "\n")
	return err
}

func columnHeaders(columns []column) []string {
	headers := make([]string, len(columns))
	for index, column := range columns {
		headers[index] = column.header
	}
	return headers
}

func stdoutIsTerminal() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func colorsEnabled(flags *rootFlags) bool {
	_, noColor := os.LookupEnv("NO_COLOR")
	return stdoutIsTerminal() && !flags.NoColor && !noColor
}

// sanitizeText removes all terminal escape sequences and control characters.
func sanitizeText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(s))
}

// sanitizeColoredText removes unsafe terminal escape sequences and control
// characters while preserving standard 7-bit CSI SGR color sequences.
func sanitizeColoredText(s string) string {
	p := ansi.GetParser()
	defer ansi.PutParser(p)

	var out strings.Builder
	out.Grow(len(s))

	var state byte
	styled := false
	for rest := s; len(rest) > 0; {
		seq, width, n, newState := ansi.DecodeSequence(rest, state, p)
		state = newState
		if n == 0 {
			break
		}
		rest = rest[n:]

		if width > 0 {
			out.WriteString(seq)
			continue
		}
		if newState == ansi.NormalState && strings.HasPrefix(seq, "\x1b[") {
			cmd := ansi.Cmd(p.Command())
			if cmd.Final() == 'm' && cmd.Prefix() == 0 && cmd.Intermediate() == 0 {
				out.WriteString(seq)
				styled = !isSGRReset(p.Params())
			}
		}
	}
	if styled {
		out.WriteString(ansi.ResetStyle)
	}
	return out.String()
}

func isSGRReset(params ansi.Params) bool {
	return len(params) == 0 || (len(params) == 1 && !params[0].HasMore() && params[0].Param(0) == 0)
}
