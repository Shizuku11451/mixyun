// Package gitsync keeps the library of computers in step through a Git
// repository the user owns, a private one on GitHub (#62): each computer
// merges what the others pushed with what changed on it since it last
// synced, three ways, from the copy of that sync it keeps, and pushes the
// result as one commit.
//
// What syncs is what a backup holds (internal/app's backupParts): the
// settings that aren't of one computer, the library and its play log,
// where episodes were left, the queue when the user wants it, the add-ons
// with their storage, and the covers chosen for playlists. The repository
// keeps them as plain files, so that its history reads and rolls back.
//
// The package knows neither windows nor MyGo: Local is the data folder as
// the app has it, and Remote the repository.
package gitsync

import (
	"crypto/sha1"
	"encoding/hex"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The files of the data folder that sync, by their path in it, with
// slashes.
const (
	SettingsFile  = "settings.json"
	LibraryFile   = "library.json"
	PlaysFile     = "plays.jsonl"
	PositionsFile = "positions.json"
	QueueFile     = "queue.json"
	AddonsDir     = "addons"
	CoversDir     = "mix-covers"
)

// Parts are the files and folders of the data folder that sync, those a
// backup holds.
var Parts = []string{SettingsFile, LibraryFile, PlaysFile, PositionsFile, QueueFile, AddonsDir, CoversDir}

// LocalSettings are the keys of settings.json that belong to one computer,
// and stay out of the repository: where its music and its downloads are,
// its audio output and its Spotify device, the tools it runs and the files
// it reads colours from, how much of its disk the caches take, the ports
// and the address its rooms and its overlay listen on, whether it went
// through the first run, and its volume, which its speakers set, and
// which would change the repository at every turn of the knob.
var LocalSettings = []string{
	"musicFolders", "downloadsFolder", "outputDevice", "spotifyDevice", "volume",
	"ytdlpPath", "jsRuntime", "colorFile", "cacheSizeMb", "movingCoversMb",
	"roomPort", "roomAddress", "overlayPort", "firstRunDone", "performanceLog",
}

// MaxFileSize is the largest file that syncs: GitHub refuses files of
// 100 MB, and warns past 50.
const MaxFileSize = 50 << 20

// File is a file of the data folder: its bytes, and when it last changed.
type File struct {
	Data []byte
	Mod  time.Time
}

// Synced tells whether the file at p, a path in the data folder with
// slashes, syncs; queue tells whether the queue does.
func Synced(p string, queue bool) bool {
	if !fs.ValidPath(p) || strings.Contains(p, `\`) || p == "." {
		return false
	}
	base := path.Base(p)
	if strings.HasSuffix(base, ".tmp") || base == ".DS_Store" || base == "Thumbs.db" || base == "desktop.ini" {
		return false
	}
	switch p {
	case SettingsFile, LibraryFile, PlaysFile, PositionsFile:
		return true
	case QueueFile:
		return queue
	}
	for _, dir := range []string{AddonsDir, CoversDir} {
		if strings.HasPrefix(p, dir+"/") {
			return true
		}
	}
	return false
}

// blobSHA is the name Git gives a file of these bytes.
func blobSHA(data []byte) string {
	h := sha1.New()
	h.Write([]byte("blob " + strconv.Itoa(len(data)) + "\x00"))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// sortedKeys are m's keys, in order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
