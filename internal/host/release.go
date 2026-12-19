package host

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/a-jay98/ledgerlens/internal/control"
)

// Fetcher finds the latest published release.
type Fetcher interface {
	Latest(ctx context.Context) (control.Release, error)
}

// HTTPFetcher reads release.json from the GitHub release feed and checks its
// keyless cosign signature (release.json.bundle, from the same workflow as the
// image), because tag and commit are not covered by the image signature.
type HTTPFetcher struct {
	URL    string // default ReleaseJSONURL; the bundle is URL + ".bundle"
	Client *http.Client
	Runner Runner // runs cosign verify-blob; nil skips verification (tests only)
	TmpDir string // default os.TempDir()
}

// Latest implements Fetcher. The result is verified, validated and bound to
// ImageRepo; a release.json can never point the updater at another image.
func (f HTTPFetcher) Latest(ctx context.Context) (control.Release, error) {
	url := f.URL
	if url == "" {
		url = ReleaseJSONURL
	}
	body, err := f.get(ctx, url)
	if err != nil {
		return control.Release{}, err
	}
	if f.Runner != nil {
		bundle, err := f.get(ctx, url+".bundle")
		if err != nil {
			return control.Release{}, fmt.Errorf("release.json is not signed: %w", err)
		}
		if err := f.verifyBlob(ctx, body, bundle); err != nil {
			return control.Release{}, err
		}
	}
	return ParseRelease(body)
}

func (f HTTPFetcher) verifyBlob(ctx context.Context, body, bundle []byte) error {
	dir, err := os.MkdirTemp(f.TmpDir, "release-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	blob, bun := filepath.Join(dir, "release.json"), filepath.Join(dir, "release.json.bundle")
	if err := os.WriteFile(blob, body, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(bun, bundle, 0o600); err != nil {
		return err
	}
	_, err = f.Runner.Run(ctx, Cmd{Name: "cosign", Args: []string{
		"verify-blob", "--bundle", bun,
		"--certificate-identity", CertIdentity,
		"--certificate-oidc-issuer", CertOIDCIssuer,
		blob,
	}})
	if err != nil {
		return fmt.Errorf("release.json signature verification failed: %w", err)
	}
	return nil
}

func (f HTTPFetcher) get(ctx context.Context, url string) ([]byte, error) {
	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: %s", filepath.Base(url), resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256<<10))
}

var (
	tagRe    = regexp.MustCompile(`^r[1-9][0-9]*$`)
	digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	commitRe = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// ParseRelease validates release.json. The image field must equal ImageRepo.
func ParseRelease(b []byte) (control.Release, error) {
	var r control.Release
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("release.json: %w", err)
	}
	switch {
	case !tagRe.MatchString(r.Tag):
		return r, fmt.Errorf("release.json: bad tag %q", r.Tag)
	case !digestRe.MatchString(r.Digest):
		return r, fmt.Errorf("release.json: bad digest %q", r.Digest)
	case !commitRe.MatchString(r.Commit):
		return r, fmt.Errorf("release.json: bad commit %q", r.Commit)
	case r.Image != ImageRepo:
		return r, fmt.Errorf("release.json: unexpected image %q", r.Image)
	}
	return r, nil
}

// tagNumber parses r<N>; ok is false for anything else.
func tagNumber(tag string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(tag, "r"))
	return n, err == nil && tagRe.MatchString(tag)
}

// Verifier checks the signature on an image digest.
type Verifier interface {
	Verify(ctx context.Context, r control.Release) error
}

// CosignVerifier shells out to `cosign verify` for a keyless signature made by
// this repository's release workflow on main.
type CosignVerifier struct{ Runner Runner }

// Verify implements Verifier.
func (v CosignVerifier) Verify(ctx context.Context, r control.Release) error {
	_, err := v.Runner.Run(ctx, Cmd{Name: "cosign", Args: []string{
		"verify", imageRef(r),
		"--certificate-identity", CertIdentity,
		"--certificate-oidc-issuer", CertOIDCIssuer,
	}})
	if err != nil {
		return fmt.Errorf("signature verification failed: %w", err)
	}
	return nil
}

// Health probes the running app.
type Health interface {
	// Commit returns the git commit the running app reports, once healthy.
	Commit(ctx context.Context) (string, error)
}

// HTTPHealth polls /api/health.
type HTTPHealth struct {
	URL    string
	Client *http.Client
}

// Commit implements Health.
func (h HTTPHealth) Commit(ctx context.Context) (string, error) {
	url, client := h.URL, h.Client
	if url == "" {
		url = HealthURL
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("health: %s", resp.Status)
	}
	var body struct {
		Status string `json:"status"`
		Commit string `json:"commit"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body); err != nil {
		return "", err
	}
	if body.Status != "ok" {
		return "", fmt.Errorf("health: status %q", body.Status)
	}
	return body.Commit, nil
}
