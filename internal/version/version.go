// Package version holds OpenLog's version number, the one place it is
// set: the About dialog, exported files, the update check and the
// installers (scripts/version.sh reads it) all take it from here.
package version

// Number is OpenLog's version in semantic versioning (MAJOR.MINOR.PATCH).
// Bump it as CLAUDE.md describes ("Versioning") in the change that
// warrants it; a release is the tag v<Number>.
const Number = "1.0.0"
