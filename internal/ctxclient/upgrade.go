package ctxclient

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// UpgradeOptions задает параметры самообновления бинарника ctx.
type UpgradeOptions struct {
	BaseURL        string // Базовый URL ctx-serve (http://...) или произвольный release URL
	ReleaseURL     string // Явный URL каталога релизов (перекрывает BaseURL/downloads)
	CurrentVersion string
	TargetPath     string // Путь к бинарнику для замены (по умолчанию os.Executable())
	GOOS           string // По умолчанию runtime.GOOS
	GOARCH         string // По умолчанию runtime.GOARCH
	Force          bool
	HTTPClient     *http.Client
}

// UpgradeResult описывает итог проверки или установки обновления ctx.
type UpgradeResult struct {
	PreviousVersion string `json:"previous_version,omitempty"`
	TargetVersion   string `json:"target_version,omitempty"`
	AssetName       string `json:"asset_name"`
	TargetPath      string `json:"target_path"`
	SHA256          string `json:"sha256"`
	Updated         bool   `json:"updated"`
}

type versionResponse struct {
	Version            string   `json:"version"`
	DownloadsAvailable bool     `json:"downloads_available"`
	Platforms          []string `json:"platforms"`
}

// UpgradeBinary скачивает ctx-{os}-{arch} и checksums.txt, строго сверяет SHA-256 (fail-closed)
// и атомарно заменяет текущий бинарник.
func UpgradeBinary(ctx context.Context, opts UpgradeOptions) (*UpgradeResult, error) {
	goos := strings.TrimSpace(opts.GOOS)
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := strings.TrimSpace(opts.GOARCH)
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	targetPath := strings.TrimSpace(opts.TargetPath)
	if targetPath == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("определение пути текущего бинарника: %w", err)
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		targetPath = exe
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}

	assetName := fmt.Sprintf("ctx-%s-%s", goos, goarch)
	if strings.EqualFold(goos, "windows") {
		assetName += ".exe"
	}
	downloadsBase := strings.TrimRight(strings.TrimSpace(opts.ReleaseURL), "/")
	targetVersion := ""

	if downloadsBase == "" {
		base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
		if base == "" {
			return nil, errors.New("не указан URL CTX Hub или --release-url")
		}
		if ver, err := fetchServerVersion(ctx, httpClient, base); err == nil && ver != nil {
			targetVersion = strings.TrimSpace(ver.Version)
			if !opts.Force && targetVersion != "" && opts.CurrentVersion != "" && targetVersion == opts.CurrentVersion {
				return &UpgradeResult{
					PreviousVersion: opts.CurrentVersion,
					TargetVersion:   targetVersion,
					AssetName:       assetName,
					TargetPath:      targetPath,
					Updated:         false,
				}, nil
			}
		}
		downloadsBase = base + "/downloads"
	}

	checksums, err := fetchChecksums(ctx, httpClient, downloadsBase+"/checksums.txt")
	if err != nil {
		return nil, fmt.Errorf("загрузка checksums.txt (fail-closed): %w", err)
	}
	expectedSHA, ok := checksums[assetName]
	if !ok || len(expectedSHA) != 64 {
		return nil, fmt.Errorf("в checksums.txt отсутствует валидный SHA-256 для %s", assetName)
	}

	binData, err := fetchURLBytes(ctx, httpClient, downloadsBase+"/"+assetName, 200<<20)
	if err != nil {
		return nil, fmt.Errorf("скачивание %s: %w", assetName, err)
	}
	sum := sha256.Sum256(binData)
	actualSHA := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualSHA, expectedSHA) {
		return nil, fmt.Errorf("несовпадение SHA-256 для %s: ожидалось %s, получено %s", assetName, expectedSHA, actualSHA)
	}

	dir := filepath.Dir(targetPath)
	tmpFile, err := os.CreateTemp(dir, ".ctx-upgrade-*")
	if err != nil {
		return nil, fmt.Errorf("создание временного файла в %s: %w", dir, err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(binData); err != nil {
		_ = tmpFile.Close()
		return nil, fmt.Errorf("запись обновления: %w", err)
	}
	if err := tmpFile.Chmod(0o755); err != nil {
		_ = tmpFile.Close()
		return nil, fmt.Errorf("chmod обновления: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return nil, fmt.Errorf("закрытие временного файла: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return nil, fmt.Errorf("атомарная замена %s: %w", targetPath, err)
	}
	cleanupTmp = false

	return &UpgradeResult{
		PreviousVersion: opts.CurrentVersion,
		TargetVersion:   targetVersion,
		AssetName:       assetName,
		TargetPath:      targetPath,
		SHA256:          actualSHA,
		Updated:         true,
	}, nil
}

func fetchServerVersion(ctx context.Context, client *http.Client, baseURL string) (*versionResponse, error) {
	raw, err := fetchURLBytes(ctx, client, baseURL+"/api/v1/version", 1<<20)
	if err != nil {
		return nil, err
	}
	var out versionResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func fetchChecksums(ctx context.Context, client *http.Client, url string) (map[string]string, error) {
	raw, err := fetchURLBytes(ctx, client, url, 1<<20)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		name = filepath.Base(name)
		if len(hash) == 64 && name != "" {
			out[name] = hash
		}
	}
	if len(out) == 0 {
		return nil, errors.New("checksums.txt пуст")
	}
	return out, nil
}

func fetchURLBytes(ctx context.Context, client *http.Client, url string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d для %s", resp.StatusCode, url)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}
