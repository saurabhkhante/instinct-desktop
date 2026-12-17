package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
)

// maxUploadBytes caps one attachment. Files cross from the UI as base64, so
// this also bounds memory.
const maxUploadBytes = 25 << 20

// OutgoingFile is one attachment handed over by the UI.
type OutgoingFile struct {
	Name string `json:"name"`
	Mime string `json:"mime"`
	Data string `json:"data"` // base64
	// DurationMs is the length of a voice note or video, when known.
	DurationMs int64 `json:"durationMs,omitempty"`
	// Poster is a still frame (base64 JPEG) to show before a video plays.
	Poster string `json:"poster,omitempty"`
	// Waveform is a voice note's loudness over time: base64 of 1 to 64 bytes.
	Waveform string `json:"waveform,omitempty"`
}

// uploadOpts are the optional extras of an upload.
type uploadOpts struct {
	Waveform   string // voice note: base64 of 1 to 64 loudness bytes
	DurationMs int64
	Poster     []byte
}

func (f OutgoingFile) opts() uploadOpts {
	o := uploadOpts{DurationMs: f.DurationMs, Waveform: f.Waveform}
	if f.Poster != "" {
		if p, err := base64.StdEncoding.DecodeString(f.Poster); err == nil && len(p) > 0 && len(p) <= 2<<20 {
			o.Poster = p
		}
	}
	return o
}

func (f OutgoingFile) decode() (name, mimeType string, data []byte, err error) {
	data, err = base64.StdEncoding.DecodeString(f.Data)
	if err != nil {
		return "", "", nil, errors.New("couldn't read the attachment")
	}
	if len(data) == 0 {
		return "", "", nil, errors.New("the attachment is empty")
	}
	if len(data) > maxUploadBytes {
		return "", "", nil, fmt.Errorf("%s is larger than 25 MB", f.Name)
	}
	name = filepath.Base(strings.TrimSpace(f.Name))
	mimeType = strings.TrimSpace(f.Mime)
	if mimeType == "" {
		mimeType = mime.TypeByExtension(filepath.Ext(name))
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	if name == "" || name == "." {
		exts, _ := mime.ExtensionsByType(mimeType)
		name = "attachment"
		if len(exts) > 0 {
			name += exts[0]
		}
	}
	return name, mimeType, data, nil
}

// upload reserves a slot with Instinct, sends the bytes to the storage URL it
// hands back, and returns the upload id to attach to a message. The storage
// request carries only the headers Instinct asked for: never our cookies.
func (c *apiClient) upload(ctx context.Context, name, mimeType string, data []byte) (string, error) {
	return c.uploadWith(ctx, name, mimeType, data, uploadOpts{})
}

// put sends bytes to a storage address with only the headers the server asked
// for. Session cookies never go there.
func (c *apiClient) put(ctx context.Context, method, addr string, headers []uploadHeader, contentType, what string, data []byte) error {
	u, err := url.Parse(addr)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("Instinct returned an upload address we won't use")
	}
	if method = strings.ToUpper(method); method == "" {
		method = "PUT"
	}
	req, err := fhttp.NewRequestWithContext(ctx, method, addr, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(data))
	hasType := false
	for _, h := range headers {
		req.Header.Set(h.Name, h.Value)
		hasType = hasType || strings.EqualFold(h.Name, "content-type")
	}
	if !hasType {
		req.Header.Set("content-type", contentType)
	}
	resp, err := c.long.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("the upload timed out")
		}
		return fmt.Errorf("couldn't upload %s: %w", what, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("couldn't upload %s (storage said %d %s)", what, resp.StatusCode, truncate(body, 120))
	}
	return nil
}

type uploadHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func (c *apiClient) uploadWith(ctx context.Context, name, mimeType string, data []byte, o uploadOpts) (string, error) {
	sum := sha256.Sum256(data)
	const q = `mutation ($input: CreateAppChatUploadInput!) {
		createAppChatUpload(input: $input) {
			uploadId uploadUrl uploadMethod uploadHeaders { name value }
			posterUploadUrl posterUploadHeaders { name value }
		}
	}`
	var d struct {
		R *struct {
			UploadID      string         `json:"uploadId"`
			UploadURL     string         `json:"uploadUrl"`
			UploadMethod  string         `json:"uploadMethod"`
			UploadHeaders []uploadHeader `json:"uploadHeaders"`
			PosterURL     string         `json:"posterUploadUrl"`
			PosterHeaders []uploadHeader `json:"posterUploadHeaders"`
		} `json:"createAppChatUpload"`
	}
	in := map[string]any{"mimeType": mimeType, "byteSize": len(data), "sha256": base64.StdEncoding.EncodeToString(sum[:]), "filename": name}
	// Instinct takes a length only for a voice note, and only with its waveform.
	if w, err := base64.StdEncoding.DecodeString(o.Waveform); err == nil && len(w) >= 1 && len(w) <= 64 &&
		o.DurationMs > 0 && strings.HasPrefix(mimeType, "audio/") {
		in["durationMs"] = o.DurationMs
		in["waveform"] = o.Waveform
	}
	if err := c.gql(ctx, q, map[string]any{"input": in}, &d); err != nil {
		return "", err
	}
	if d.R == nil || d.R.UploadID == "" || d.R.UploadURL == "" {
		return "", errors.New("Instinct didn't accept the attachment")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if err := c.put(ctx, d.R.UploadMethod, d.R.UploadURL, d.R.UploadHeaders, mimeType, name, data); err != nil {
		return "", err
	}
	// The still frame is a nicety: a video without one still sends.
	if len(o.Poster) > 0 && d.R.PosterURL != "" {
		_ = c.put(ctx, "PUT", d.R.PosterURL, d.R.PosterHeaders, "image/jpeg", "the video preview", o.Poster)
	}
	return d.R.UploadID, nil
}
