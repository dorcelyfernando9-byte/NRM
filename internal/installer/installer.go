package installer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"nrm/internal/builder"
	"nrm/internal/config"
	"nrm/internal/firewall"
	"nrm/internal/registry"
	"nrm/internal/ui"
)

// Result describes the outcome of installing a single toolchain.
type Result struct {
	Artifact  registry.Artifact
	SHA256    string
	Cached    bool
	Duration  time.Duration
	BytesDown int64
}

// Installer handles parallel toolchain downloads, SHA256 verification, and deduplicated caching.
type Installer struct {
	Paths    config.Paths
	Client   *http.Client
	UI       *ui.Printer
	Session  *ui.DownloadSession
	Firewall *firewall.Policy
	// per-destDir and per-cacheKey serialization
	destMu  sync.Map // map[destDir]*sync.Mutex
	cacheMu sync.Map // map[cacheKey]*sync.Mutex
}

// New creates an Installer with sensible HTTP timeouts.
func New(paths config.Paths, printer *ui.Printer) *Installer {
	return &Installer{
		Paths:    paths,
		Client:   &http.Client{Timeout: 30 * time.Minute},
		UI:       printer,
		Session:  ui.NewDownloadSession(),
		Firewall: firewall.Default(),
	}
}

func (in *Installer) getMu(m *sync.Map, key string) *sync.Mutex {
	v, _ := m.LoadOrStore(key, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// InstallAll installs all requested artifacts concurrently (bounded by maxWorkers).
func (in *Installer) InstallAll(ctx context.Context, artifacts []registry.Artifact, lock map[string]config.LockEntry, maxWorkers int) ([]Result, error) {
	if maxWorkers <= 0 {
		maxWorkers = 4
	}
	if err := in.Paths.Ensure(); err != nil {
		return nil, err
	}

	type job struct {
		idx int
		art registry.Artifact
	}
	jobs := make(chan job, len(artifacts))
	results := make([]Result, len(artifacts))
	errs := make([]error, len(artifacts))

	var wg sync.WaitGroup
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				expectedSHA := ""
				if entry, ok := lock[j.art.Tool]; ok && entry.Version == j.art.Version && entry.URL == j.art.URL {
					expectedSHA = entry.SHA256
				}
				res, err := in.installOne(ctx, j.art, expectedSHA)
				results[j.idx] = res
				errs[j.idx] = err
			}
		}()
	}

	for i, art := range artifacts {
		jobs <- job{idx: i, art: art}
	}
	close(jobs)
	wg.Wait()

	// Print session summary after all downloads
	anyDownloaded := false
	for _, r := range results {
		if !r.Cached && r.BytesDown > 0 {
			anyDownloaded = true
			break
		}
	}
	if anyDownloaded {
		summary := in.Session.Summary()
		if in.UI != nil {
			fmt.Fprintf(in.UI.Out, "\n%s %s\n",
				in.UI.NeonGradient("⬛ Session total:"),
				in.UI.Bold(summary),
			)
		}
	}

	for _, err := range errs {
		if err != nil {
			return results, err
		}
	}
	return results, nil
}

func (in *Installer) installOne(ctx context.Context, art registry.Artifact, expectedSHA string) (Result, error) {
	start := time.Now()
	destDir := in.Paths.ToolchainDir(art.Tool, art.Version)
	marker := filepath.Join(destDir, ".nrm-ok")

	destMu := in.getMu(&in.destMu, destDir)
	destMu.Lock()
	defer destMu.Unlock()

	if data, err := os.ReadFile(marker); err == nil {
		storedSHA := string(data)
		if len(storedSHA) > 0 && storedSHA[len(storedSHA)-1] == '\n' {
			storedSHA = storedSHA[:len(storedSHA)-1]
		}
		return Result{
			Artifact: art,
			SHA256:   storedSHA,
			Cached:   true,
			Duration: time.Since(start),
		}, nil
	}

	cacheKey := sha256Hex([]byte(art.URL))
	cacheFile := filepath.Join(in.Paths.Cache, cacheKey+"."+art.ArchiveType)

	cacheMu := in.getMu(&in.cacheMu, cacheKey)
	cacheMu.Lock()

	var actualSHA string
	needDownload := true

	if _, err := os.Stat(cacheFile); err == nil {
		if sha, err := fileSHA256(cacheFile); err == nil {
			if expectedSHA == "" || sha == expectedSHA {
				actualSHA = sha
				needDownload = false
			} else {
				_ = os.Remove(cacheFile)
			}
		}
	}

	var bytesDown int64
	if needDownload {
		label := fmt.Sprintf("%s@%s", art.Tool, art.Version)
		var dlErr error
		actualSHA, bytesDown, dlErr = in.download(ctx, art.URL, cacheFile, label)
		cacheMu.Unlock()
		if dlErr != nil {
			return Result{}, fmt.Errorf("download %s@%s: %w", art.Tool, art.Version, dlErr)
		}
	} else {
		cacheMu.Unlock()
		if in.UI != nil {
			in.UI.Info("Using cached %s@%s", art.Tool, art.Version)
		}
	}

	if expectedSHA != "" && actualSHA != expectedSHA {
		_ = os.Remove(cacheFile)
		return Result{}, fmt.Errorf("checksum mismatch for %s@%s: expected %s, got %s",
			art.Tool, art.Version, expectedSHA, actualSHA)
	}

	if in.UI != nil {
		in.UI.Info("Extracting %s@%s...", art.Tool, art.Version)
	}
	if err := registry.ExtractArchive(cacheFile, art.ArchiveType, destDir, art.Tool); err != nil {
		return Result{}, fmt.Errorf("extract %s@%s: %w", art.Tool, art.Version, err)
	}

	if art.BuildKind != "" {
		spec := builder.Spec{
			Kind:    art.BuildKind,
			Tool:    art.Tool,
			Version: art.Version,
			GOOS:    runtime.GOOS,
		}
		if err := builder.Build(ctx, destDir, spec, in.UI); err != nil {
			return Result{}, fmt.Errorf("build %s@%s: %w", art.Tool, art.Version, err)
		}
	}

	if art.SourceBuildHint != "" && in.UI != nil {
		in.UI.Warn("%s@%s: %s", art.Tool, art.Version, art.SourceBuildHint)
	}

	if err := os.WriteFile(marker, []byte(actualSHA+"\n"), 0o644); err != nil {
		return Result{}, err
	}

	return Result{
		Artifact:  art,
		SHA256:    actualSHA,
		Cached:    false,
		Duration:  time.Since(start),
		BytesDown: bytesDown,
	}, nil
}

// download fetches url to dest with a live neon progress bar and returns (sha256hex, bytes, error).
func (in *Installer) download(ctx context.Context, url, dest, label string) (string, int64, error) {
	const maxAttempts = 3
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		sum, n, err := in.downloadOnce(ctx, url, dest, label)
		if err == nil {
			return sum, n, nil
		}
		lastErr = err
		// Don't retry on context cancellation or permanent client errors
		if ctx.Err() != nil {
			return "", 0, err
		}
		if attempt < maxAttempts {
			backoff := time.Duration(attempt*attempt) * time.Second
			if in.UI != nil {
				in.UI.Warn("Download failed (attempt %d/%d): %v — retrying in %s", attempt, maxAttempts, err, backoff)
			}
			select {
			case <-ctx.Done():
				return "", 0, ctx.Err()
			case <-time.After(backoff):
			}
		}
	}
	return "", 0, fmt.Errorf("download failed after %d attempts: %w", maxAttempts, lastErr)
}

func (in *Installer) downloadOnce(ctx context.Context, url, dest, label string) (string, int64, error) {
	if err := in.Firewall.CheckURL(url); err != nil {
		return "", 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("User-Agent", "nrm-nova-runtime-manager/0.5")

	resp, err := in.Client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", 0, fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}

	total := resp.ContentLength // -1 if unknown

	// Setup progress bar
	var pb *ui.ProgressBar
	if in.UI != nil {
		pb = ui.NewProgressBar(label, total, in.UI, in.Session)
	}

	// Use os.CreateTemp to avoid partial-file races
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".nrm-dl-*")
	if err != nil {
		return "", 0, err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName) // no-op if renamed
	}()

	hasher := sha256.New()
	var written int64

	buf := make([]byte, 32*1024)
	reader := resp.Body
	for {
		n, readErr := reader.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if _, wErr := tmp.Write(chunk); wErr != nil {
				_ = tmp.Close()
				return "", 0, wErr
			}
			hasher.Write(chunk)
			written += int64(n)
			if pb != nil {
				pb.Set(written)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = tmp.Close()
			return "", 0, readErr
		}
	}

	if err := tmp.Close(); err != nil {
		return "", 0, err
	}

	sum := hex.EncodeToString(hasher.Sum(nil))
	if pb != nil {
		pb.Finish(written)
	}

	if err := os.Rename(tmpName, dest); err != nil {
		return "", 0, err
	}
	return sum, written, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
