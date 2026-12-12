package gitsync

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

func TestWebDAVSync(t *testing.T) {
	var lock sync.Mutex
	var saved []byte
	var version int
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		lock.Lock()
		defer lock.Unlock()
		user, password, ok := request.BasicAuth()
		if !ok || user != "listener" || password != "test pass" || request.URL.Path != "/私人目录/mixyun-sync-v1.json" {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		tag := fmt.Sprintf(`"v%d"`, version)
		switch request.Method {
		case http.MethodGet:
			if saved == nil {
				writer.WriteHeader(http.StatusNotFound)
				return
			}
			writer.Header().Set("ETag", tag)
			writer.Write(saved)
		case http.MethodPut:
			if saved == nil && request.Header.Get("If-None-Match") != "*" || saved != nil && request.Header.Get("If-Match") != tag {
				writer.WriteHeader(http.StatusPreconditionFailed)
				return
			}
			if version == 1 {
				version++
				writer.WriteHeader(http.StatusPreconditionFailed)
				return
			}
			saved, _ = io.ReadAll(request.Body)
			version++
			writer.WriteHeader(http.StatusCreated)
		default:
			t.Errorf("unexpected request %s", request.Method)
		}
	}))
	defer server.Close()
	device := func(song string) *Syncer {
		remote, err := NewWebDAV(server.URL+"/私人目录/", "listener", "test pass", server.Client().Transport)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, LibraryFile), []byte(library(song)), 0o600); err != nil {
			t.Fatal(err)
		}
		return &Syncer{Dir: dir, Remote: remote}
	}
	first, second := device("one"), device("two")
	if preview, err := first.Preview(t.Context()); err != nil || !preview.First || preview.Commit != "" {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	if head, err := first.Remote.Head(t.Context()); err != nil || head.SHA != "" {
		t.Fatal("preview wrote to the server")
	}
	for _, client := range []*Syncer{first, second, first} {
		if _, err := client.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	for _, client := range []*Syncer{first, second} {
		data, err := os.ReadFile(filepath.Join(client.Dir, LibraryFile))
		if err != nil || !slices.Equal(liked(t, string(data)), []string{"one", "two"}) {
			t.Fatalf("library: %s %v", data, err)
		}
	}
	lock.Lock()
	saved = nil
	lock.Unlock()
	if _, err := first.Sync(t.Context()); !errors.Is(err, ErrDAVVersion) {
		t.Fatalf("missing snapshot after sync: %v", err)
	}
}

func TestWebDAVRejectsUnsafeTargets(t *testing.T) {
	for _, folder := range []string{"http://nas/", "https://user@nas/", "https://nas/?key=value", "https://nas/#share", "https:///"} {
		if _, err := NewWebDAV(folder, "user", "pass", nil); !errors.Is(err, ErrDAVAddress) {
			t.Errorf("accepted %s", folder)
		}
	}
	for _, response := range []int{200, 302, 401, 403} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.Method != http.MethodGet || request.URL.Path != "/mixyun-sync-v1.json" {
				t.Error("sent an unexpected request")
			}
			writer.Header().Set("Location", "/redirect")
			writer.Header().Set("ETag", `W/"weak"`)
			writer.WriteHeader(response)
		}))
		remote, err := NewWebDAV(server.URL, "user", "pass", server.Client().Transport)
		if err != nil {
			t.Fatal(err)
		}
		client := &Syncer{Dir: t.TempDir(), Remote: remote}
		_, err = client.Sync(t.Context())
		server.Close()
		if err == nil {
			t.Errorf("accepted response %d", response)
		}
	}
}

func TestWebDAVMalformedSnapshotKeepsLocalData(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			t.Error("overwrote invalid snapshot")
		}
		writer.Header().Set("ETag", `"v1"`)
		fmt.Fprint(writer, `{"version":1,"updated":"2026-12-01T00:00:00Z","files":{"library.json":"e2JhZA=="}}`)
	}))
	defer server.Close()
	remote, err := NewWebDAV(server.URL, "user", "pass", server.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	client := &Syncer{Dir: t.TempDir(), Remote: remote}
	path := filepath.Join(client.Dir, LibraryFile)
	if err := os.WriteFile(path, []byte(library("local")), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Sync(t.Context()); !errors.Is(err, ErrDAVVersion) {
		t.Fatalf("unexpected sync result: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != library("local") {
		t.Fatal("bad snapshot replaced local data")
	}
}
