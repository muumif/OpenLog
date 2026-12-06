// Package contests holds OpenLog's own contest definitions, built into
// the program. The definitions are licensed under CC BY 4.0 (LICENSE);
// docs/CONTEST-FORMAT.md describes the format.
package contests

import "embed"

// FS holds the definition files (*.yaml).
//
//go:embed *.yaml
var FS embed.FS
