package export

import (
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
)

// Format is a log file format the log can be exported in, and for some
// imported from.
type Format struct {
	Name    string   // as the front ends and the CLI give it: cabrillo, adif, ...
	Label   string   // menu caption
	Ext     string   // file extension, with the dot
	Aliases []string // other names accepted for it, e.g. cbr
	Import  []string // file extensions an import accepts; nil when it cannot be imported
	write   func(io.Writer, *Context) error
}

// Formats are the export formats in menu order.
var Formats = []Format{
	{Name: "cabrillo", Label: "Cabrillo", Ext: ".log", Aliases: []string{"cbr", "log"}, Import: []string{".log", ".cbr", ".txt"},
		write: func(w io.Writer, c *Context) error { return WriteCabrillo(w, c, CabrilloOptions{ClaimedScore: true}) }},
	{Name: "edi", Label: "EDI", Ext: ".edi", write: writeEDIFirstBand},
	{Name: "adif", Label: "ADIF", Ext: ".adi", Aliases: []string{"adi"}, Import: []string{".adi", ".adif"}, write: WriteADIF},
	{Name: "text", Label: "Tab-delimited text", Ext: ".txt", Aliases: []string{"txt", "tab"}, write: WriteText},
	{Name: "csv", Label: "Plain CSV", Ext: ".csv", write: WriteCSV},
	{Name: "summary", Label: "Summary", Ext: ".txt", write: WriteSummary},
}

// FormatNames lists the format names, e.g. for command line help.
func FormatNames() []string {
	names := make([]string, len(Formats))
	for i, f := range Formats {
		names[i] = f.Name
	}
	return names
}

// FindFormat finds a format by name or alias, ignoring case.
func FindFormat(name string) (Format, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, f := range Formats {
		if f.Name == name || slices.Contains(f.Aliases, name) {
			return f, true
		}
	}
	return Format{}, false
}

// Write writes the log in a format (see Formats).
func Write(w io.Writer, c *Context, format string) error {
	f, ok := FindFormat(format)
	if !ok {
		return fmt.Errorf("unknown export format %q", format)
	}
	return f.write(w, c)
}

// FileName proposes the name of an export file, e.g. CQWW.log for
// Cabrillo and CQWW-summary.txt for the summary.
func FileName(contestID, format string) string {
	f, ok := FindFormat(format)
	if !ok {
		return contestID + ".txt"
	}
	if f.Name == "summary" {
		return contestID + "-summary" + f.Ext
	}
	return contestID + f.Ext
}

// ImportFormatFor is the import format of a file by its extension:
// cabrillo for .log and .cbr files, else adif.
func ImportFormatFor(filename string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".log", ".cbr":
		return "cabrillo"
	}
	return "adif"
}

// ImportExts are the file extensions an import of format accepts; all
// importable ones for "".
func ImportExts(format string) []string {
	var out []string
	for _, f := range Formats {
		if format == "" || f.Name == format {
			for _, e := range f.Import {
				if !slices.Contains(out, e) {
					out = append(out, e)
				}
			}
		}
	}
	return out
}

// writeEDIFirstBand writes the EDI log of the first band in the log.
func writeEDIFirstBand(w io.Writer, c *Context) error {
	b := ""
	if bands := EDIBands(c); len(bands) > 0 {
		b = bands[0]
	}
	return WriteEDI(w, c, EDIOptions{Band: b})
}
