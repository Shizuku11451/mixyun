package gitsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const davLimit = 64 << 20

var (
	ErrDAVAddress = errors.New("webdav: expected a private HTTPS folder and username")
	ErrDAVVersion = errors.New("webdav: missing strong ETag or unsupported snapshot")
)

type WebDAV struct {
	endpoint string
	username string
	password string
	client   http.Client
	head     Head
	blobs    map[string][]byte
	entries  []Entry
}

type davSnapshot struct {
	Version int               `json:"version"`
	Updated time.Time         `json:"updated"`
	Files   map[string][]byte `json:"files"`
}

func NewWebDAV(folder, username, password string, transport http.RoundTripper) (*WebDAV, error) {
	address, err := url.Parse(strings.TrimSpace(folder))
	if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil || address.RawQuery != "" || address.ForceQuery || address.Fragment != "" || username == "" || strings.Contains(username, ":") || password == "" {
		return nil, ErrDAVAddress
	}
	return &WebDAV{
		endpoint: address.JoinPath("mixyun-sync-v1.json").String(), username: username, password: password,
		client: http.Client{Transport: transport, Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

func (remote *WebDAV) ID() string {
	return "webdav:" + blobSHA([]byte(remote.endpoint+"\x00"+remote.username))
}

func (remote *WebDAV) request(ctx context.Context, method string, body []byte, parent Head) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, remote.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, ErrDAVAddress
	}
	request.SetBasicAuth(remote.username, remote.password)
	request.Header.Set("Cache-Control", "no-cache")
	if method == http.MethodPut {
		request.Header.Set("Content-Type", "application/json")
		if parent.SHA == "" {
			request.Header.Set("If-None-Match", "*")
		} else {
			request.Header.Set("If-Match", parent.SHA)
		}
	}
	response, err := remote.client.Do(request)
	if err != nil {
		return nil, err
	}
	switch response.StatusCode {
	case http.StatusOK:
		return response, nil
	case http.StatusCreated, http.StatusNoContent:
		if method == http.MethodPut {
			return response, nil
		}
	case http.StatusNotFound:
		if method == http.MethodGet {
			return response, nil
		}
	case http.StatusPreconditionFailed:
		err = ErrMoved
	case http.StatusUnauthorized:
		err = ErrBadToken
	case http.StatusForbidden:
		err = ErrForbidden
	case http.StatusRequestEntityTooLarge:
		err = ErrTooBig
	}
	response.Body.Close()
	if err == nil {
		err = fmt.Errorf("webdav: HTTP %d", response.StatusCode)
	}
	return nil, err
}

func validDAVFile(path string, content []byte) bool {
	if !Synced(path, true) || content == nil || len(content) > MaxFileSize {
		return false
	}
	return !core(path) || path == PlaysFile || json.Valid(content) && !bytes.Equal(bytes.TrimSpace(content), []byte("null"))
}

func (remote *WebDAV) Head(ctx context.Context) (Head, error) {
	response, err := remote.request(ctx, http.MethodGet, nil, Head{})
	if err != nil {
		return Head{}, err
	}
	defer response.Body.Close()
	remote.head, remote.entries, remote.blobs = Head{}, nil, nil
	if response.StatusCode == http.StatusNotFound {
		return Head{}, nil
	}
	tag := response.Header.Get("ETag")
	if len(tag) < 2 || tag[0] != '"' || tag[len(tag)-1] != '"' || strings.ContainsRune(tag[1:len(tag)-1], '"') {
		return Head{}, ErrDAVVersion
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, davLimit+1))
	if err != nil {
		return Head{}, err
	}
	if len(data) > davLimit {
		return Head{}, ErrTooBig
	}
	var snapshot davSnapshot
	if json.Unmarshal(data, &snapshot) != nil || snapshot.Version != 1 || snapshot.Files == nil || snapshot.Updated.IsZero() {
		return Head{}, ErrDAVVersion
	}
	remote.blobs = make(map[string][]byte, len(snapshot.Files))
	for path, content := range snapshot.Files {
		if !validDAVFile(path, content) {
			return Head{}, ErrDAVVersion
		}
		sha := blobSHA(content)
		remote.blobs[sha] = content
		remote.entries = append(remote.entries, Entry{Path: path, Type: "blob", Mode: "100644", SHA: sha})
	}
	remote.head = Head{SHA: tag, Time: snapshot.Updated}
	return remote.head, nil
}

func (remote *WebDAV) Tree(_ context.Context, head Head) ([]Entry, error) {
	if head.SHA != remote.head.SHA {
		return nil, ErrMoved
	}
	return remote.entries, nil
}

func (remote *WebDAV) Blob(_ context.Context, sha string) ([]byte, error) {
	data, ok := remote.blobs[sha]
	if !ok {
		return nil, ErrDAVVersion
	}
	return data, nil
}

func (remote *WebDAV) Push(ctx context.Context, parent Head, tree []Entry, blobs map[string][]byte, _ string) (Head, error) {
	snapshot := davSnapshot{Version: 1, Updated: time.Now().UTC(), Files: map[string][]byte{}}
	total := 0
	for _, entry := range tree {
		if entry.Path == ReadmeFile {
			continue
		}
		content, ok := blobs[entry.SHA]
		if !ok {
			content, ok = remote.blobs[entry.SHA]
		}
		if !ok || !validDAVFile(entry.Path, content) {
			return Head{}, ErrDAVVersion
		}
		total += len(content)
		if total > davLimit*3/4 {
			return Head{}, ErrTooBig
		}
		snapshot.Files[entry.Path] = content
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return Head{}, err
	}
	if len(data) > davLimit {
		return Head{}, ErrTooBig
	}
	response, err := remote.request(ctx, http.MethodPut, data, parent)
	if err != nil {
		return Head{}, err
	}
	response.Body.Close()
	head, err := remote.Head(ctx)
	if err != nil {
		return Head{}, err
	}
	if !head.Time.Equal(snapshot.Updated) || len(remote.entries) != len(snapshot.Files) {
		return Head{}, ErrMoved
	}
	for _, entry := range remote.entries {
		if content, ok := snapshot.Files[entry.Path]; !ok || !bytes.Equal(content, remote.blobs[entry.SHA]) {
			return Head{}, ErrMoved
		}
	}
	return head, nil
}
