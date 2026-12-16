package broker

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// Match the tracked LF format in the trusted copy. Git identifies text files
// and reports explicit attributes, which remain the project's responsibility.
func restoreTrackedLF(root string, status []byte) error {
	for _, record := range strings.Split(string(status), "\x00") {
		metadata, name, ok := strings.Cut(record, "\t")
		if !ok || !trackedLFWithWindowsEndings(metadata) {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(name))
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		original, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err = os.WriteFile(path, bytes.ReplaceAll(original, []byte("\r\n"), []byte("\n")), info.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

func trackedLFWithWindowsEndings(metadata string) bool {
	fields := strings.Fields(metadata)
	return len(fields) == 3 && fields[0] == "i/lf" && (fields[1] == "w/crlf" || fields[1] == "w/mixed") && fields[2] == "attr/"
}
