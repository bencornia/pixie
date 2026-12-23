package device

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"time"
)

// api sends HTTP requests to one clock.
type api struct {
	Base string
	HTTP *http.Client
}

// newAPI returns an api for the clock at host (an IP address or host name).
func newAPI(host string) api {
	return api{Base: "http://" + host, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// do sends a request and returns the response body, or an error for a non-2xx status.
func (a api) do(ctx context.Context, method, path, contentType string, body io.Reader) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, a.Base+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, bytes.TrimSpace(data))
	}
	return data, nil
}

// getJSON reads an API path and decodes the JSON answer into v.
func (a api) getJSON(ctx context.Context, path string, v any) error {
	data, err := a.do(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

// sendJSON sends v as JSON to an API path.
func (a api) sendJSON(ctx context.Context, method, path string, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = a.do(ctx, method, path, "application/json", bytes.NewReader(body))
	return err
}

// ReadFile downloads a file from the clock file system, for example /ICONS/pixie.gif.
func (a api) ReadFile(ctx context.Context, fsPath string) ([]byte, error) {
	return a.do(ctx, http.MethodGet, fsPath, "", nil)
}

// uploadTo posts data as a multipart file named fsPath to an upload endpoint.
func (a api) uploadTo(ctx context.Context, endpoint, fsPath string, data []byte) error {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", fsPath)
	if err != nil {
		return err
	}
	if _, err := fw.Write(data); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	_, err = a.do(ctx, http.MethodPost, endpoint, mw.FormDataContentType(), &body)
	return err
}
