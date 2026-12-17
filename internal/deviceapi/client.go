// Package deviceapi is the client for the Kindle2Notion device API (v1),
// served under /api/device. API calls never follow redirects and the token
// is only ever sent to the configured origin.
package deviceapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/IvanCCO/k2n-sync/internal/buildinfo"
	"github.com/IvanCCO/k2n-sync/internal/wait"
)

// DefaultBaseURL is the production origin.
const DefaultBaseURL = "https://www.kindletwonotion.com"

// PartSize is the size of every upload part but the last.
const PartSize = 524288

var (
	safeID     = regexp.MustCompile("^[a-zA-Z0-9_-]{1,80}$")
	tokenShape = regexp.MustCompile(`^k2n_dev_[A-Za-z0-9_-]{43}$`)
)

// ValidToken reports whether token has the shape of a device token.
func ValidToken(token string) bool { return tokenShape.MatchString(token) }

// Challenge starts linking a device.
type Challenge struct {
	DeviceCode string `json:"deviceCode"`
	UserCode   string `json:"userCode"`
	VerifyURL  string `json:"verifyUrl"`
	Interval   int    `json:"interval"`
	ExpiresIn  int    `json:"expiresIn"`
}

// Release is the build of the latest version for this platform.
type Release struct {
	Version string `json:"-"`
	Bytes   int64  `json:"bytes"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
}

// Delivery is one answer of the deliver route. Status is "preparing" (call
// again with this value as the cursor), "sending" (call again in a few
// seconds), "sent", "up_to_date" or "action_required" (the user resolves
// Reason on the site at URL).
type Delivery struct {
	Status       string `json:"status"`
	After        string `json:"after,omitempty"`
	Continuation string `json:"continuation,omitempty"`
	Completed    int    `json:"completed"`
	Total        int    `json:"total"`
	Books        int    `json:"books"`
	Highlights   int    `json:"highlights"`
	Reason       string `json:"reason"`
	URL          string `json:"url"`
}

// Source is a highlights file ready to upload.
type Source interface {
	io.ReaderAt
	Size() int64
	Digest() string
	// Check returns an error if the file changed since it was hashed.
	Check() error
}

// Client talks to one origin.
type Client struct {
	base string
	http *http.Client
}

// New returns a client for site, which must be an HTTPS origin, or HTTP on
// loopback for development.
func New(site string) (*Client, error) {
	u, err := url.Parse(strings.TrimSuffix(site, "/"))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RequestURI() != "/" || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost"))) {
		return nil, ErrSite
	}
	return &Client{u.Scheme + "://" + u.Host, &http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// BaseURL is the origin, without a trailing slash.
func (c *Client) BaseURL() string { return c.base }

func (c *Client) resolve(raw string) (string, error) {
	if strings.HasPrefix(raw, "/") {
		raw = c.base + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Scheme+"://"+u.Host != c.base {
		return "", ErrResponse
	}
	return u.String(), nil
}

func (c *Client) request(ctx context.Context, method, path, token string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+"/api/device/"+path, body)
	if err != nil {
		return nil, ErrResponse
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	platform := runtime.GOOS
	if platform == "darwin" {
		platform = "macos"
	}
	req.Header.Set("K2N-App-Version", buildinfo.Version)
	req.Header.Set("K2N-Platform", platform)
	req.Header.Set("K2N-Arch", runtime.GOARCH)
	req.Header.Set("User-Agent", "k2n-sync/"+buildinfo.Version+" ("+platform+"; "+runtime.GOARCH+")")
	return req, nil
}

func (c *Client) do(req *http.Request, out any) error {
	res, err := c.http.Do(req)
	if err != nil {
		return ErrOffline
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return failure(req, res)
	}
	if out == nil {
		io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil {
		return ErrOffline
	}
	if len(data) > 65536 || json.Unmarshal(data, out) != nil {
		return ErrResponse
	}
	return nil
}

// failure maps an error response to the error the caller acts on.
func failure(req *http.Request, res *http.Response) error {
	var body struct {
		Error         string
		ReceivedParts *int
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&body)
	switch res.StatusCode {
	case 401:
		return ErrAuth
	case 402:
		return ErrPlan
	case 403, 404, 410:
		if strings.HasSuffix(req.URL.Path, "/pair/poll") {
			return ErrExpired
		}
	case 426:
		return ErrUpdate
	case 429:
		seconds, err := strconv.ParseUint(res.Header.Get("Retry-After"), 10, 32)
		if err != nil || seconds == 0 {
			seconds = 60
		}
		return RateLimitError(time.Duration(seconds) * time.Second)
	}
	if strings.HasSuffix(req.URL.Path, "/deliver") && (res.StatusCode == 404 || body.Error == "import_not_ready") {
		return ErrImportGone
	}
	switch res.StatusCode {
	case 409, 413, 422:
		switch body.Error {
		case "sha256_mismatch":
			return ErrMismatch
		case "source_incomplete":
			if body.ReceivedParts != nil {
				return incomplete(*body.ReceivedParts)
			}
		case "invalid_source_encoding", "unsupported_clipping_format", "unsupported_clipping_language", "clipping_limit_100kb", "no_clippings_found", "file_too_large", "source_storage_quota", "invalid_source_part", "source_part_conflict":
			return RejectedError(body.Error)
		}
		return RejectedError("invalid_source")
	}
	if res.StatusCode >= 500 {
		return ErrOffline
	}
	return ErrResponse
}

func (c *Client) json(ctx context.Context, path, token string, in, out any) error {
	timeout := 15 * time.Second
	if strings.HasSuffix(path, "/complete") || strings.HasSuffix(path, "/deliver") {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	method := http.MethodGet
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return ErrResponse
		}
		body = bytes.NewReader(data)
		method = http.MethodPost
	}
	req, err := c.request(ctx, method, path, token, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.do(req, out)
}

// Start asks for a linking code.
func (c *Client) Start(ctx context.Context) (Challenge, error) {
	var ch Challenge
	err := c.json(ctx, "pair/start", "", map[string]string{"lang": "en"}, &ch)
	if err != nil {
		return ch, err
	}
	ch.VerifyURL, err = c.resolve(ch.VerifyURL)
	if err != nil || ch.DeviceCode == "" || ch.UserCode == "" || len(ch.UserCode) > 64 || strings.ContainsAny(ch.UserCode, "\r\n\x1b") {
		return ch, ErrResponse
	}
	return ch, nil
}

// Poll checks whether the user approved the link. It returns ErrPending
// until then, and the device token once approved.
func (c *Client) Poll(ctx context.Context, deviceCode string) (string, error) {
	var answer struct{ Token, Status string }
	err := c.json(ctx, "pair/poll", "", map[string]string{"deviceCode": deviceCode}, &answer)
	if err != nil {
		return "", err
	}
	if answer.Status == "pending" {
		return "", ErrPending
	}
	if answer.Status == "expired" || answer.Status == "denied" {
		return "", ErrExpired
	}
	if answer.Status != "approved" || !ValidToken(answer.Token) {
		return "", ErrResponse
	}
	return answer.Token, nil
}

// Me checks the account. It returns the account page and ErrPlan when the
// plan is inactive, or ErrUpdate when this version is no longer accepted.
func (c *Client) Me(ctx context.Context, token string) (string, error) {
	var answer struct {
		AccountURL string
		Plan       struct{ Active *bool }
		Update     struct{ Required bool }
	}
	if err := c.json(ctx, "me", token, nil, &answer); err != nil {
		return "", err
	}
	if answer.Update.Required {
		return "", ErrUpdate
	}
	if answer.Plan.Active == nil {
		return "", ErrResponse
	}
	address, _ := c.resolve(answer.AccountURL)
	if !*answer.Plan.Active {
		return address, ErrPlan
	}
	return address, nil
}

// Upload sends src: admission, the missing parts in order, then complete
// until the server reports it imported. It returns the import ID;
// ErrAlreadyImported comes with the ID when the server already had this file.
func (c *Client) Upload(ctx context.Context, token string, src Source) (string, error) {
	if err := src.Check(); err != nil {
		return "", err
	}
	size := src.Size()
	var ticket struct {
		Status, ImportID                     string
		PartBytes, TotalParts, ReceivedParts int
	}
	if err := c.json(ctx, "clippings", token, map[string]any{"sha256": src.Digest(), "bytes": size}, &ticket); err != nil {
		return "", err
	}
	if !safeID.MatchString(ticket.ImportID) {
		return "", ErrResponse
	}
	if ticket.Status == "unchanged" {
		return ticket.ImportID, ErrAlreadyImported
	}
	total := int((size + PartSize - 1) / PartSize)
	next := ticket.ReceivedParts
	switch ticket.Status {
	case "processing":
		next = total
	case "upload":
		if ticket.PartBytes != PartSize || ticket.TotalParts != total {
			return "", ErrResponse
		}
	default:
		return "", ErrResponse
	}
	path := "clippings/" + ticket.ImportID
	repairs := 0
	for {
		if next < 0 || next > total {
			return "", ErrResponse
		}
		for ; next < total; next++ {
			if err := c.putPart(ctx, token, path, src, next); err != nil {
				return "", err
			}
		}
		var result struct{ Status string }
		err := c.json(ctx, path+"/complete", token, map[string]string{"sha256": src.Digest()}, &result)
		var missing incomplete
		if errors.As(err, &missing) && int(missing) < total {
			repairs++
			if repairs > 2 {
				return "", RejectedError("source_incomplete")
			}
			next = int(missing)
		} else if err != nil {
			return "", err
		} else if result.Status == "imported" {
			return ticket.ImportID, nil
		} else if result.Status != "processing" {
			return "", ErrResponse
		}
		if err = wait.Sleep(ctx, time.Second); err != nil {
			return "", err
		}
	}
}

func (c *Client) putPart(ctx context.Context, token, path string, src Source, index int) error {
	if err := src.Check(); err != nil {
		return err
	}
	offset := int64(index) * PartSize
	n := min(src.Size()-offset, PartSize)
	req, err := c.request(ctx, http.MethodPut, fmt.Sprintf("%s/parts/%d", path, index), token, io.NewSectionReader(src, offset, n))
	if err != nil {
		return err
	}
	req.ContentLength = n
	req.Header.Set("Content-Type", "application/octet-stream")
	return c.do(req, nil)
}

// Deliver asks the server to send an imported file on to Notion. cursor is
// the previous answer when it was "preparing", or the zero value.
func (c *Client) Deliver(ctx context.Context, token, importID, digest string, cursor Delivery) (Delivery, error) {
	if !safeID.MatchString(importID) {
		return Delivery{}, ErrResponse
	}
	body := map[string]string{"sha256": digest}
	if cursor.Status == "preparing" {
		if cursor.After != "" {
			body["after"] = cursor.After
		}
		if cursor.Continuation != "" {
			body["continuation"] = cursor.Continuation
		}
	}
	var d Delivery
	if err := c.json(ctx, "clippings/"+importID+"/deliver", token, body, &d); err != nil {
		return Delivery{}, err
	}
	switch d.Status {
	case "preparing":
		if len(d.After) > 64 || len(d.Continuation) > 4096 {
			return Delivery{}, ErrResponse
		}
	case "sending", "sent", "up_to_date":
	case "action_required":
		// Only a page on this origin is ever offered to the user.
		d.URL, _ = c.resolve(d.URL)
	default:
		return Delivery{}, ErrResponse
	}
	return d, nil
}

// Event sends one telemetry event: a type and an optional technical error
// code. Failures are ignored.
func (c *Client) Event(ctx context.Context, token, kind, code string) {
	if token == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	event := map[string]string{"type": kind}
	if code != "" {
		event["errorCode"] = code
	}
	_ = c.json(ctx, "events", token, map[string]any{"events": []any{event}}, nil)
}

// Latest returns the latest version and its build for this platform. URL is
// empty when there is no build for this platform.
func (c *Client) Latest(ctx context.Context) (Release, error) {
	var manifest struct {
		LatestVersion string
		Platforms     map[string]Release
	}
	err := c.json(ctx, "version", "", nil, &manifest)
	r := manifest.Platforms[runtime.GOOS+"-"+runtime.GOARCH]
	r.Version = manifest.LatestVersion
	return r, err
}

// Download writes the build at raw to w, without the token. raw must be on
// this origin or HTTPS.
func (c *Client) Download(ctx context.Context, raw string, w io.Writer) error {
	address, err := c.resolve(raw)
	if err != nil {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return ErrResponse
		}
		address = u.String()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return ErrResponse
	}
	// Release hosts redirect to their file storage. The size and SHA-256 from
	// the HTTPS manifest are what make the download trusted, so HTTPS
	// redirects are fine here; API calls still never follow redirects.
	downloads := &http.Client{Timeout: c.http.Timeout, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || next.URL.Scheme != "https" || next.URL.User != nil {
			return ErrResponse
		}
		return nil
	}}
	res, err := downloads.Do(req)
	if err != nil {
		return ErrOffline
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return ErrResponse
	}
	const limit = 64 << 20
	if n, err := io.Copy(w, io.LimitReader(res.Body, limit+1)); err != nil || n == 0 || n > limit {
		return ErrResponse
	}
	return nil
}
