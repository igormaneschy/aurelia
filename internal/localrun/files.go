package localrun

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/igormaneschy/aurelia/internal/ipc"
)

const (
	maxGeneratedFiles = 20
	maxGeneratedDepth = 4
)

var generatedSkipDirs = map[string]bool{
	".git":         true,
	".next":        true,
	".venv":        true,
	"__pycache__":  true,
	"build":        true,
	"dist":         true,
	"node_modules": true,
	"target":       true,
	"uploads":      true,
	"vendor":       true,
	"venv":         true,
}

var generatedSkipNames = map[string]bool{
	".env":       true,
	"id_rsa":     true,
	"id_ed25519": true,
}

func scanGeneratedFiles(root string, since time.Time, runID string) []ipc.GeneratedFile {
	if root == "" || since.IsZero() {
		return nil
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	if info, err := os.Stat(rootAbs); err != nil || !info.IsDir() {
		return nil
	}
	cutoff := since.Add(-2 * time.Second)
	var files []ipc.GeneratedFile
	_ = filepath.WalkDir(rootAbs, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		rel, relErr := filepath.Rel(rootAbs, path)
		if relErr != nil || rel == "." {
			return nil
		}
		if entry.IsDir() {
			if generatedSkipDirs[entry.Name()] || strings.Count(rel, string(filepath.Separator)) >= maxGeneratedDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if info.Size() <= 0 || info.Size() > ipc.MaxDownloadBytes {
			return nil
		}
		if info.ModTime().Before(cutoff) {
			return nil
		}
		if generatedSkipNames[entry.Name()] || generatedSkipNames[strings.ToLower(entry.Name())] {
			return nil
		}
		lower := strings.ToLower(entry.Name())
		if strings.HasSuffix(lower, ".pem") || strings.HasSuffix(lower, ".key") ||
			strings.HasSuffix(lower, ".p12") || strings.HasSuffix(lower, ".pfx") {
			return nil
		}
		files = append(files, ipc.GeneratedFile{
			Path:    path,
			RelPath: filepath.ToSlash(rel),
			Name:    entry.Name(),
			Size:    info.Size(),
			ModTime: info.ModTime().UTC().Format(time.RFC3339),
			RunID:   runID,
		})
		if len(files) >= maxGeneratedFiles {
			return fs.SkipAll
		}
		return nil
	})
	sort.Slice(files, func(i, j int) bool {
		if files[i].ModTime != files[j].ModTime {
			return files[i].ModTime > files[j].ModTime
		}
		return files[i].RelPath < files[j].RelPath
	})
	return files
}

// mentionedGeneratedFiles finds existing workspace files referenced in the final
// assistant message when a download request did not create a new file during
// the run (for example "send the snapshot you made earlier"). The reported
// ModTime is the current run time so the client anchors the card to this turn.
func mentionedGeneratedFiles(root, text, runID string, generatedAt time.Time) []ipc.GeneratedFile {
	if root == "" || strings.TrimSpace(text) == "" {
		return nil
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	tokens := strings.FieldsFunc(text, func(r rune) bool {
		if unicode.IsSpace(r) {
			return true
		}
		switch r {
		case 0x60, '"', 0x27, '(', ')', '[', ']', '{', '}', '<', '>', ',', ';':
			return true
		}
		return false
	})
	var files []ipc.GeneratedFile
	seen := make(map[string]bool)
	for _, raw := range tokens {
		token := strings.Trim(raw, ".,;:!?*")
		if token == "" || !strings.HasPrefix(token, "/") {
			continue
		}
		abs := filepath.Clean(token)
		if seen[abs] {
			continue
		}
		rel, relErr := filepath.Rel(rootAbs, abs)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			continue
		}
		if relHasSkippedDir(rel) {
			continue
		}
		info, statErr := os.Lstat(abs)
		if statErr != nil || !info.Mode().IsRegular() || info.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		if info.Size() <= 0 || info.Size() > ipc.MaxDownloadBytes {
			continue
		}
		lower := strings.ToLower(info.Name())
		if generatedSkipNames[info.Name()] || generatedSkipNames[lower] ||
			strings.HasSuffix(lower, ".pem") || strings.HasSuffix(lower, ".key") ||
			strings.HasSuffix(lower, ".p12") || strings.HasSuffix(lower, ".pfx") {
			continue
		}
		seen[abs] = true
		files = append(files, ipc.GeneratedFile{
			Path:    abs,
			RelPath: filepath.ToSlash(rel),
			Name:    info.Name(),
			Size:    info.Size(),
			ModTime: generatedAt.UTC().Format(time.RFC3339),
			RunID:   runID,
		})
		if len(files) >= maxGeneratedFiles {
			break
		}
	}
	return files
}

func relHasSkippedDir(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if generatedSkipDirs[part] {
			return true
		}
	}
	return false
}
