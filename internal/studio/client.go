package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// APITimeout is the limit for one API request.
	APITimeout = 60 * time.Second
	// PutTimeout is the limit for one S3 PUT, including one video part.
	PutTimeout = 10 * time.Minute
	// MaxBody is how much of an API or S3 response is read.
	MaxBody = 8 << 20
)

// Client calls the upload routes and presigned PUTs. It does not follow
// redirects, so the studio key stays on the host it was sent to.
type Client struct {
	Base      string
	Key       string
	UserAgent string
	Transport http.RoundTripper
}

// Response is one answered HTTP call.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Marshal encodes a JSON body without HTML escapes and without a trailing newline.
func Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Do sends one API request. path is relative to Base, for example
// /studios/keys/self. A JSON body is checked against the embedded description
// before it is sent. A failure is not retried.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body []byte) (*Response, error) {
	if err := ValidateRequest(method, path, query, body); err != nil {
		return nil, fmt.Errorf("upload description: %w", err)
	}
	u := strings.TrimRight(c.Base, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	header := http.Header{}
	if c.Key != "" {
		header.Set("Authorization", "Bearer "+c.Key)
	}
	if len(body) > 0 {
		header.Set("Content-Type", "application/json")
	}
	return c.roundTrip(ctx, method, u, header, body, APITimeout)
}

// Put sends bytes to a presigned URL. It does not add the studio key and it
// does not retry.
func (c *Client) Put(ctx context.Context, rawURL, contentType string, body []byte) (*Response, error) {
	header := http.Header{}
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	return c.roundTrip(ctx, http.MethodPut, rawURL, header, body, PutTimeout)
}

func (c *Client) roundTrip(ctx context.Context, method, rawURL string, header http.Header, body []byte, timeout time.Duration) (*Response, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, err
	}
	req.Header = header
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	client := &http.Client{
		Transport: c.Transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxBody {
		return nil, fmt.Errorf("response from %s %s exceeded %d bytes", method, pathOf(rawURL), MaxBody)
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header.Clone(), Body: raw}, nil
}

func pathOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	return u.Path
}
