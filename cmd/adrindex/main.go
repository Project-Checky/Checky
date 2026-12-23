// Command adrindex writes docs/adr/README.md, the table of all decision records, from the records themselves.
//
// Run it from the root of the repository: go run ./cmd/adrindex
package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	if err := run(filepath.Join("docs", "adr")); err != nil {
		fmt.Fprintln(os.Stderr, "adrindex:", err)
		os.Exit(1)
	}
}

func run(folder string) error {
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return fmt.Errorf("%s not found. Run this from the repository root", folder)
	}
	records, err := readRecords(folder)
	if err != nil {
		return err
	}
	target := filepath.Join(folder, "README.md")
	if err := os.WriteFile(target, []byte(index(records)), 0o644); err != nil { //nolint:gosec // a document of the repository
		return err
	}
	fmt.Printf("wrote %s with %d records\n", target, len(records))
	return nil
}
