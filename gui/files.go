package main

import (
	"bytes"
	"context"
	"io/fs"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/brand"
	"github.com/codemodify/appkatalog/internal/pagesrv"
	"goframework.io/graphics-fonts/webfonts"
)

// The GUI's page is served by desktop-web itself from these files, at the
// app's own origin (goframework R338: no loopback server, no port): the
// page's files, the web fonts, the mark and the brand's logo, the daemon's
// pictures (media/<sha256>.png, asked of the daemon on the engine's
// thread: a short timeout), and "link" telling the page to reach the
// daemon through the relay.
type guiFiles struct {
	page    fs.FS
	katalog func() akapi.Katalog
	fonts   map[string][]byte
}

// mediaTimeout bounds a picture's question to the daemon: it blocks only
// that request, on the engine's loop or CEF's IO thread.
const mediaTimeout = 5 * time.Second

func newGUIFiles(page fs.FS, katalog func() akapi.Katalog) *guiFiles {
	faces := webfonts.Default()
	made := &guiFiles{page: page, katalog: katalog, fonts: map[string][]byte{"fonts.css": []byte(webfonts.CSS("/fonts/", faces))}}
	for _, face := range faces {
		made.fonts[face.File] = face.Data
	}
	return made
}

// Open opens a file of the page.
func (thisRef *guiFiles) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	missing := &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	switch {
	case name == "link":
		return memory(name, []byte(`{"relay":true}`)), nil
	case name == "favicon.svg":
		return memory(name, []byte(pagesrv.Favicon)), nil
	case name == "brand-logo.png":
		if logo := brand.Logo(); logo != nil {
			return memory(name, logo), nil
		}
		return nil, missing
	case strings.HasPrefix(name, "fonts/"):
		if data, ok := thisRef.fonts[strings.TrimPrefix(name, "fonts/")]; ok {
			return memory(name, data), nil
		}
		return nil, missing
	case strings.HasPrefix(name, "media/"):
		id, ok := strings.CutSuffix(strings.TrimPrefix(name, "media/"), ".png")
		katalog := thisRef.katalog()
		if !ok || strings.Contains(id, "/") || katalog == nil {
			return nil, missing
		}
		ctx, cancel := context.WithTimeout(context.Background(), mediaTimeout)
		defer cancel()
		data, err := katalog.Media(ctx, id)
		if err != nil {
			return nil, missing
		}
		return memory(name, data), nil
	}
	return thisRef.page.Open(name)
}

// memoryFile is a file held in memory.
type memoryFile struct {
	*bytes.Reader
	name string
	size int64
}

func memory(name string, data []byte) fs.File {
	return &memoryFile{Reader: bytes.NewReader(data), name: name, size: int64(len(data))}
}

func (thisRef *memoryFile) Stat() (fs.FileInfo, error) { return thisRef, nil }
func (thisRef *memoryFile) Close() error               { return nil }
func (thisRef *memoryFile) Name() string {
	return thisRef.name[strings.LastIndex(thisRef.name, "/")+1:]
}
func (thisRef *memoryFile) Size() int64        { return thisRef.size }
func (thisRef *memoryFile) Mode() fs.FileMode  { return 0o444 }
func (thisRef *memoryFile) ModTime() time.Time { return time.Time{} }
func (thisRef *memoryFile) IsDir() bool        { return false }
func (thisRef *memoryFile) Sys() any           { return nil }
