package localrun

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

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
	".env":         true,
	"id_rsa":       true,
	"id_ed25519":   true,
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
