// Package lastfm implements Last.fm Web Services v2.0 desktop authentication,
// Now Playing updates, and offline-queued scrobbling.
package lastfm

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultEndpoint = "https://ws.audioscrobbler.com/2.0/"
	authPageURL     = "https://www.last.fm/api/auth/"
	maxBatchSize    = 50
	maxQueueSize    = 500
)

// Last.fm API error codes relevant to auth and retry behavior.
const (
	ErrCodeOperationFailed        = 8
	ErrCodeInvalidSessionKey      = 9
	ErrCodeServiceOffline         = 11
	ErrCodeTokenNotAuthorized     = 14
	ErrCodeTokenExpired           = 15
	ErrCodeTemporarilyUnavailable = 16
	ErrCodeRateLimitExceeded      = 29
	ErrCodeProRequired            = 33
)

// APIError is an error returned by the Last.fm API.
type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("last.fm error %d: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("last.fm error %d", e.Code)
}

// Retryable reports whether the error is transient and a scrobble should remain queued.
func (e *APIError) Retryable() bool {
	switch e.Code {
	case ErrCodeOperationFailed, ErrCodeServiceOffline, ErrCodeTemporarilyUnavailable, ErrCodeRateLimitExceeded:
		return true
	}
	return false
}

// Credentials holds the Last.fm application and user session credentials.
type Credentials struct {
	APIKey       string
	SharedSecret string
	SessionKey   string
}

// Session is returned by auth.getSession after the user authorizes a token.
type Session struct {
	Name string
	Key  string
}

// Track describes a song for Now Playing and Scrobble requests.
type Track struct {
	Artist      string `json:"artist"`
	Title       string `json:"track"`
	Album       string `json:"album,omitempty"`
	AlbumArtist string `json:"albumArtist,omitempty"`
	DurationSec int    `json:"duration,omitempty"`
	Timestamp   int64  `json:"timestamp"`
}

// ShouldScrobble implements Last.fm's official scrobbling rules:
// the track must be at least 30 seconds long, and listened for at least
// half its duration or 4 minutes (whichever comes first). When trackLen
// is unknown (<= 0), at least 30 seconds of listening is required.
func ShouldScrobble(trackLen, elapsed time.Duration) bool {
	if elapsed <= 0 {
		return false
	}
	if trackLen <= 0 {
		return elapsed >= 30*time.Second
	}
	if trackLen < 30*time.Second {
		return false
	}
	half := trackLen / 2
	return elapsed >= half || elapsed >= 4*time.Minute
}

// Sign computes the Last.fm api_sig for params (excluding format and callback).
func Sign(params map[string]string, sharedSecret string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k == "format" || k == "callback" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(params[k])
	}
	b.WriteString(sharedSecret)
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// AuthURL returns the browser URL where the listener authorizes token.
func AuthURL(apiKey, token string) string {
	v := url.Values{}
	v.Set("api_key", apiKey)
	v.Set("token", token)
	return authPageURL + "?" + v.Encode()
}

// Client talks to Last.fm's API.
type Client struct {
	Endpoint string
	HTTP     *http.Client
}

func (c *Client) endpoint() string {
	if c != nil && c.Endpoint != "" {
		return c.Endpoint
	}
	return defaultEndpoint
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *Client) call(ctx context.Context, httpMethod string, creds Credentials, params map[string]string, out any) error {
	if strings.TrimSpace(creds.APIKey) == "" || strings.TrimSpace(creds.SharedSecret) == "" {
		return errors.New("last.fm API key and shared secret are required")
	}
	signed := make(map[string]string, len(params)+2)
	for k, v := range params {
		signed[k] = v
	}
	signed["api_key"] = strings.TrimSpace(creds.APIKey)
	if creds.SessionKey != "" {
		signed["sk"] = strings.TrimSpace(creds.SessionKey)
	}
	sig := Sign(signed, strings.TrimSpace(creds.SharedSecret))

	form := url.Values{}
	for k, v := range signed {
		form.Set(k, v)
	}
	form.Set("api_sig", sig)
	form.Set("format", "json")

	var req *http.Request
	var err error
	if httpMethod == http.MethodGet {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint()+"?"+form.Encode(), nil)
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(), strings.NewReader(form.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	if err != nil {
		return err
	}
	return c.request(req, out)
}

func (c *Client) request(req *http.Request, out any) error {
	req.Header.Set("User-Agent", "MyGoMusicCustom/1.0")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		var transport *url.Error
		if errors.As(err, &transport) {
			return fmt.Errorf("last.fm request: %w", transport.Err)
		}
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var apiErr struct {
		Error   int    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &apiErr) == nil && apiErr.Error != 0 {
		return &APIError{Code: apiErr.Error, Message: apiErr.Message}
	}
	if resp.StatusCode >= 500 {
		return &APIError{Code: ErrCodeTemporarilyUnavailable, Message: resp.Status}
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("last.fm HTTP %s", resp.Status)
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("last.fm response: %w", err)
		}
	}
	return nil
}

type ChartAlbum struct {
	Title    string
	Artist   string
	ImageURL string
}

// TagAlbums reads a public tag chart with the app's API key.
func (c *Client) TagAlbums(ctx context.Context, apiKey, tag string) ([]ChartAlbum, error) {
	query := url.Values{
		"method": {"tag.getTopAlbums"}, "api_key": {apiKey},
		"tag": {tag}, "limit": {"30"}, "format": {"json"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint()+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Albums struct {
			Album []struct {
				Name   string `json:"name"`
				Artist struct {
					Name string `json:"name"`
				} `json:"artist"`
				Image []struct {
					URL string `json:"#text"`
				} `json:"image"`
			} `json:"album"`
		} `json:"albums"`
	}
	if err := c.request(req, &result); err != nil {
		return nil, err
	}
	albums := make([]ChartAlbum, 0, len(result.Albums.Album))
	for _, item := range result.Albums.Album {
		album := ChartAlbum{Title: item.Name, Artist: item.Artist.Name}
		for _, image := range item.Image {
			if strings.HasPrefix(image.URL, "https://lastfm.freetls.fastly.net/") ||
				strings.HasPrefix(image.URL, "https://lastfm-img2.akamaized.net/") {
				album.ImageURL = image.URL
			}
		}
		albums = append(albums, album)
	}
	return albums, nil
}

// GetToken requests a temporary desktop auth token.
func (c *Client) GetToken(ctx context.Context, creds Credentials) (string, error) {
	var resp struct {
		Token string `json:"token"`
	}
	creds.SessionKey = ""
	if err := c.call(ctx, http.MethodGet, creds, map[string]string{"method": "auth.getToken"}, &resp); err != nil {
		return "", err
	}
	if resp.Token == "" {
		return "", errors.New("last.fm returned an empty auth token")
	}
	return resp.Token, nil
}

// GetSession exchanges an authorized token for a permanent session key.
func (c *Client) GetSession(ctx context.Context, creds Credentials, token string) (Session, error) {
	var resp struct {
		Session struct {
			Name string `json:"name"`
			Key  string `json:"key"`
		} `json:"session"`
	}
	creds.SessionKey = ""
	err := c.call(ctx, http.MethodGet, creds, map[string]string{
		"method": "auth.getSession",
		"token":  token,
	}, &resp)
	if err != nil {
		return Session{}, err
	}
	if resp.Session.Key == "" {
		return Session{}, errors.New("last.fm returned an empty session key")
	}
	return Session{Name: resp.Session.Name, Key: resp.Session.Key}, nil
}

// UpdateNowPlaying reports the currently playing track to Last.fm.
func (c *Client) UpdateNowPlaying(ctx context.Context, creds Credentials, t Track) error {
	if creds.SessionKey == "" || strings.TrimSpace(t.Artist) == "" || strings.TrimSpace(t.Title) == "" {
		return nil
	}
	params := map[string]string{
		"method": "track.updateNowPlaying",
		"artist": t.Artist,
		"track":  t.Title,
	}
	if t.Album != "" {
		params["album"] = t.Album
	}
	if t.AlbumArtist != "" {
		params["albumArtist"] = t.AlbumArtist
	}
	if t.DurationSec > 0 {
		params["duration"] = strconv.Itoa(t.DurationSec)
	}
	return c.call(ctx, http.MethodPost, creds, params, nil)
}

// ScrobbleBatch submits up to 50 scrobbles in a single Last.fm API call.
func (c *Client) ScrobbleBatch(ctx context.Context, creds Credentials, tracks []Track) error {
	if len(tracks) == 0 {
		return nil
	}
	if creds.SessionKey == "" {
		return &APIError{Code: ErrCodeInvalidSessionKey, Message: "missing session key"}
	}
	if len(tracks) > maxBatchSize {
		tracks = tracks[:maxBatchSize]
	}
	params := map[string]string{
		"method": "track.scrobble",
	}
	for i, t := range tracks {
		idx := "[" + strconv.Itoa(i) + "]"
		params["artist"+idx] = t.Artist
		params["track"+idx] = t.Title
		params["timestamp"+idx] = strconv.FormatInt(t.Timestamp, 10)
		if t.Album != "" {
			params["album"+idx] = t.Album
		}
		if t.AlbumArtist != "" {
			params["albumArtist"+idx] = t.AlbumArtist
		}
		if t.DurationSec > 0 {
			params["duration"+idx] = strconv.Itoa(t.DurationSec)
		}
	}
	return c.call(ctx, http.MethodPost, creds, params, nil)
}

// Queue persists pending scrobbles on disk and flushes them in batches.
type Queue struct {
	mu     sync.Mutex
	path   string
	items  []Track
	client *Client
}

// NewQueue loads any pending scrobbles from path (in-memory only if path == "").
func NewQueue(path string, client *Client) *Queue {
	if client == nil {
		client = &Client{}
	}
	q := &Queue{path: path, client: client}
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			var items []Track
			if json.Unmarshal(data, &items) == nil {
				q.items = items
			}
		}
	}
	return q
}

// Len returns the number of pending scrobbles waiting to be uploaded.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

// Enqueue appends t to the queue and persists it.
func (q *Queue) Enqueue(t Track) {
	if strings.TrimSpace(t.Artist) == "" || strings.TrimSpace(t.Title) == "" || t.Timestamp <= 0 {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items = append(q.items, t)
	if len(q.items) > maxQueueSize {
		q.items = q.items[len(q.items)-maxQueueSize:]
	}
	q.saveLocked()
}

// Flush uploads queued scrobbles in batches. It returns the number of items
// uploaded and any error that stopped flushing (leaving remaining items queued).
func (q *Queue) Flush(ctx context.Context, creds Credentials) (int, error) {
	if creds.APIKey == "" || creds.SharedSecret == "" || creds.SessionKey == "" {
		return 0, nil
	}
	sent := 0
	for {
		q.mu.Lock()
		if len(q.items) == 0 {
			q.mu.Unlock()
			return sent, nil
		}
		n := min(len(q.items), maxBatchSize)
		batch := make([]Track, n)
		copy(batch, q.items[:n])
		q.mu.Unlock()

		err := q.client.ScrobbleBatch(ctx, creds, batch)
		if err != nil {
			var apiErr *APIError
			if errors.As(err, &apiErr) && !apiErr.Retryable() && apiErr.Code != ErrCodeInvalidSessionKey {
				// Permanent payload error: drop the failing batch so later scrobbles aren't blocked forever.
				q.mu.Lock()
				if len(q.items) >= n {
					q.items = q.items[n:]
				} else {
					q.items = nil
				}
				q.saveLocked()
				q.mu.Unlock()
			}
			return sent, err
		}

		q.mu.Lock()
		if len(q.items) >= n {
			q.items = q.items[n:]
		} else {
			q.items = nil
		}
		q.saveLocked()
		q.mu.Unlock()
		sent += n
	}
}

func (q *Queue) saveLocked() {
	if q.path == "" {
		return
	}
	if len(q.items) == 0 {
		_ = os.Remove(q.path)
		return
	}
	b, err := json.MarshalIndent(q.items, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(q.path), 0o700); err != nil {
		return
	}
	_ = os.WriteFile(q.path, b, 0o600)
}
