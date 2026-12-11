// Package treescan holds the scans of the whole module that read .go files
// without importing the packages they scan: the import boundaries, the
// kind-literal and terminal-builder walks, the base-state write scan, the
// readers survey, and the module-map and folded-write scans of
// internal/app. The Makefile's check-affected selects this package for a
// change to any Go file, so those scans run in a lane without running
// internal/checks' own suite, which a Go change selects only when an import
// or its own files change.
package treescan
