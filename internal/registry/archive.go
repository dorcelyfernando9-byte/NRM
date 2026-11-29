package registry

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ExtractArchive unpacks archivePath (tar.gz, zip, or raw) into destDir safely,
// stripping a single common top-level directory if present.
func ExtractArchive(archivePath, archiveType, destDir, toolName string) error {
	if err := os.MkdirAll(filepath.Dir(destDir), 0o755); err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp(filepath.Dir(destDir), ".nrm-extract-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	switch archiveType {
	case "tar.gz", "tgz":
		if err := extractTarGz(archivePath, tmpDir); err != nil {
			return err
		}
	case "zip":
		if err := extractZip(archivePath, tmpDir); err != nil {
			return err
		}
	case "raw":
		baseTool := filepath.Base(toolName)
		if baseTool == "" || baseTool == "." || baseTool == ".." || baseTool != toolName || strings.ContainsAny(baseTool, `/\`) {
			return fmt.Errorf("unsafe tool name %q", toolName)
		}
		if err := os.MkdirAll(filepath.Join(tmpDir, "bin"), 0o755); err != nil {
			return err
		}
		dst := filepath.Join(tmpDir, "bin", baseTool)
		if err := copyFile(archivePath, dst, 0o755); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported archive type %q", archiveType)
	}

	// Flatten single top-level directory (common in go, node, rust, bun tarballs)
	sourceRoot := tmpDir
	entries, err := os.ReadDir(tmpDir)
	if err == nil && len(entries) == 1 && entries[0].IsDir() && entries[0].Name() != "bin" {
		sourceRoot = filepath.Join(tmpDir, entries[0].Name())
	}

	if err := os.RemoveAll(destDir); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destDir), 0o755); err != nil {
		return err
	}
	return os.Rename(sourceRoot, destDir)
}

func extractTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		target, err := safeJoin(destDir, hdr.Name)
		if err != nil {
			return err
		}
		if err := verifyNoSymlinkEscape(destDir, target); err != nil {
			return err
		}

		mode := os.FileMode(hdr.Mode) & 0o777
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, mode|0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := verifyNoSymlinkEscape(destDir, target); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			out.Close()
		case tar.TypeSymlink:
			if hdr.Linkname == "" || filepath.IsAbs(hdr.Linkname) {
				return fmt.Errorf("unsafe symlink target %q", hdr.Linkname)
			}
			resolvedTarget := filepath.Clean(filepath.Join(filepath.Dir(target), hdr.Linkname))
			absDest, _ := filepath.Abs(destDir)
			absResolved, _ := filepath.Abs(resolvedTarget)
			if absResolved != absDest && !strings.HasPrefix(absResolved, absDest+string(os.PathSeparator)) {
				return fmt.Errorf("symlink %q -> %q escapes target dir", hdr.Name, hdr.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := verifyNoSymlinkEscape(destDir, target); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		}
	}
	return nil
}

func extractZip(archivePath, destDir string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer r.Close()

	for _, f := range r.File {
		target, err := safeJoin(destDir, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode()&0o777)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		out.Close()
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// safeJoin prevents ZipSlip / path-traversal attacks during extraction.
func safeJoin(base, rel string) (string, error) {
	clean := filepath.Clean(rel)
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("unsafe archive path %q", rel)
	}
	target := filepath.Join(base, clean)
	absBase, _ := filepath.Abs(base)
	absTarget, _ := filepath.Abs(target)
	if absTarget != absBase && !strings.HasPrefix(absTarget, absBase+string(os.PathSeparator)) {
		return "", fmt.Errorf("archive path escapes target dir: %q", rel)
	}
	return target, nil
}

// verifyNoSymlinkEscape ensures the deepest existing ancestor of target resolves
// within destDir after following symlinks, preventing symlink-based escapes.
func verifyNoSymlinkEscape(destDir, target string) error {
	realBase, err := filepath.EvalSymlinks(destDir)
	if err != nil {
		return err
	}
	cur := filepath.Dir(target)
	for {
		if _, err := os.Lstat(cur); err == nil {
			realCur, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return err
			}
			if realCur != realBase && !strings.HasPrefix(realCur, realBase+string(os.PathSeparator)) {
				return fmt.Errorf("symlink ancestor %q escapes target dir", cur)
			}
			return nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
