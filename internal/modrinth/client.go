package modrinth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrNotFound = errors.New("ไม่พบใน Modrinth")

type Client struct {
	BaseURL   string
	HTTP      *http.Client
	UserAgent string
}

func New() *Client {
	return &Client{
		BaseURL:   "https://api.modrinth.com/v2",
		HTTP:      &http.Client{Timeout: 30 * time.Second},
		UserAgent: "lukpeekong-pack/1.0",
	}
}

type Dependency struct {
	ProjectID      string `json:"project_id"`
	VersionID      string `json:"version_id"`
	DependencyType string `json:"dependency_type"`
}

type VersionFile struct {
	URL      string
	Filename string
	Primary  bool
	Size     int64
	SHA512   string
}

func (f *VersionFile) UnmarshalJSON(b []byte) error {
	var raw struct {
		URL      string `json:"url"`
		Filename string `json:"filename"`
		Primary  bool   `json:"primary"`
		Size     int64  `json:"size"`
		Hashes   struct {
			SHA512 string `json:"sha512"`
		} `json:"hashes"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*f = VersionFile{URL: raw.URL, Filename: raw.Filename, Primary: raw.Primary, Size: raw.Size, SHA512: raw.Hashes.SHA512}
	return nil
}

type Version struct {
	ID            string        `json:"id"`
	ProjectID     string        `json:"project_id"`
	VersionNumber string        `json:"version_number"`
	VersionType   string        `json:"version_type"`
	Files         []VersionFile `json:"files"`
	Dependencies  []Dependency  `json:"dependencies"`
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	u := strings.TrimRight(c.BaseURL, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("เชื่อมต่อ Modrinth ไม่ได้: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Modrinth ตอบกลับสถานะ %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("อ่านคำตอบจาก Modrinth ไม่ได้: %w", err)
	}
	return nil
}

func quoteList(items []string) string {
	b, _ := json.Marshal(items)
	return string(b)
}

func (c *Client) LatestVersion(ctx context.Context, slug, mc string, loaders []string) (*Version, error) {
	q := url.Values{}
	q.Set("game_versions", quoteList([]string{mc}))
	q.Set("loaders", quoteList(loaders))
	var versions []Version
	if err := c.get(ctx, "/project/"+url.PathEscape(slug)+"/version", q, &versions); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, slug)
		}
		return nil, err
	}
	if len(versions) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, slug)
	}
	best := 0
	for i := range versions {
		if typeRank(versions[i].VersionType) < typeRank(versions[best].VersionType) {
			best = i
		}
	}
	return &versions[best], nil
}

func (c *Client) ProjectSlug(ctx context.Context, projectID string) (string, error) {
	var p struct {
		Slug string `json:"slug"`
	}
	if err := c.get(ctx, "/project/"+url.PathEscape(projectID), nil, &p); err != nil {
		return "", err
	}
	return p.Slug, nil
}

func (c *Client) VersionProject(ctx context.Context, versionID string) (string, error) {
	var v Version
	if err := c.get(ctx, "/version/"+url.PathEscape(versionID), nil, &v); err != nil {
		return "", err
	}
	return v.ProjectID, nil
}

func typeRank(t string) int {
	switch t {
	case "release":
		return 0
	case "beta":
		return 1
	case "alpha":
		return 2
	}
	return 3
}
