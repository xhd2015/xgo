package overlay

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/xhd2015/xgo/support/fileutil"
)

type AbsFile string

// Overlay serves as an in-memory FS. The files map is keyed by the
// canonicalized path identity; the canonicalizer caches path resolution so
// repeated lookups do not run filepath.EvalSymlinks (and its per-component
// lstat syscalls) again.
type Overlay struct {
	files map[AbsFile]*FileOverlay
	canon *pathCanonicalizer
}

type FileOverlay struct {
	AbsFile AbsFile
	Content string

	hasOverriddenContent bool
}

func MakeOverlay() Overlay {
	return Overlay{
		files: make(map[AbsFile]*FileOverlay),
		canon: &pathCanonicalizer{},
	}
}

type pathCanonicalizer struct {
	paths sync.Map // string -> AbsFile
	dirs  sync.Map // string -> string
}

func (c *pathCanonicalizer) resolveDir(dir string) string {
	if dir == "" {
		return dir
	}
	dir = filepath.Clean(dir)
	if resolved, ok := c.dirs.Load(dir); ok {
		return resolved.(string)
	}

	resolved := dir
	if symlinkResolved, err := filepath.EvalSymlinks(dir); err == nil {
		resolved = symlinkResolved
	}
	if actual, loaded := c.dirs.LoadOrStore(dir, resolved); loaded {
		return actual.(string)
	}
	return resolved
}

func (c *pathCanonicalizer) canonicalize(raw string) AbsFile {
	// Keep the historical behavior on missing paths: EvalSymlinks fails and
	// the cleaned raw path is used as key.
	info, err := os.Lstat(raw)
	if err != nil {
		return AbsFile(raw)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if resolved, err := filepath.EvalSymlinks(raw); err == nil {
			return AbsFile(resolved)
		}
		return AbsFile(raw)
	}
	dir := filepath.Dir(raw)
	canonDir := c.resolveDir(dir)
	if canonDir == "" || canonDir == dir {
		return AbsFile(raw)
	}
	return AbsFile(filepath.Join(canonDir, filepath.Base(raw)))
}

func (c *pathCanonicalizer) key(file AbsFile) AbsFile {
	raw := filepath.Clean(filepath.FromSlash(string(file)))
	if resolved, ok := c.paths.Load(raw); ok {
		return resolved.(AbsFile)
	}

	resolved := c.canonicalize(raw)
	if actual, loaded := c.paths.LoadOrStore(raw, resolved); loaded {
		return actual.(AbsFile)
	}
	return resolved
}

// absFileKey is the uncached standalone identity used by tests/helpers.
// Overlay methods use the per-instance cached canonicalizer instead.
func absFileKey(file AbsFile) AbsFile {
	path := filepath.Clean(filepath.FromSlash(string(file)))
	info, err := os.Lstat(path)
	if err != nil {
		return AbsFile(path)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		return AbsFile(path)
	}
	dir := filepath.Dir(path)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil && resolved != dir {
		return AbsFile(filepath.Join(resolved, filepath.Base(path)))
	}
	return AbsFile(path)
}

func (o Overlay) key(file AbsFile) AbsFile {
	if o.canon != nil {
		return o.canon.key(file)
	}
	return absFileKey(file)
}

// Len returns the number of overlay entries.
func (o Overlay) Len() int {
	return len(o.files)
}

func (o Overlay) OverrideFile(absFile AbsFile, targetFile AbsFile) {
	o.files[o.key(absFile)] = &FileOverlay{
		AbsFile: o.key(targetFile),
	}
}

func (o Overlay) OverrideContent(absFile AbsFile, content string) {
	// Replaces any prior file redirect for the same identity, so a later
	// instrumented content mapping cannot leave an uninstrumented alias behind.
	o.files[o.key(absFile)] = &FileOverlay{
		Content:              content,
		hasOverriddenContent: true,
	}
}

func (o Overlay) Get(absFile AbsFile) *FileOverlay {
	return o.files[o.key(absFile)]
}

func (o Overlay) Size(absFile AbsFile) (size int64, err error) {
	overlayFile := o.Get(absFile)

	readOSFile := absFile
	if overlayFile != nil {
		if overlayFile.hasOverriddenContent {
			return int64(len(overlayFile.Content)), nil
		}
		if overlayFile.AbsFile != "" {
			readOSFile = overlayFile.AbsFile
		}
	}
	info, err := os.Stat(string(readOSFile))
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func (o Overlay) Read(absFile AbsFile) (hitContent bool, content string, err error) {
	overlayFile := o.Get(absFile)

	readOSFile := absFile
	if overlayFile != nil {
		if overlayFile.hasOverriddenContent {
			return true, overlayFile.Content, nil
		}
		if overlayFile.AbsFile != "" {
			readOSFile = overlayFile.AbsFile
		}
	}
	data, err := os.ReadFile(string(readOSFile))
	if err != nil {
		return false, "", err
	}
	return false, string(data), nil
}

func (o Overlay) ReadBytes(absFile AbsFile) (hitContent bool, content []byte, err error) {
	overlayFile := o.Get(absFile)

	readOSFile := absFile
	if overlayFile != nil {
		if overlayFile.hasOverriddenContent {
			return true, []byte(overlayFile.Content), nil
		}
		if overlayFile.AbsFile != "" {
			readOSFile = overlayFile.AbsFile
		}
	}
	data, err := os.ReadFile(string(readOSFile))
	if err != nil {
		return false, nil, err
	}
	return false, data, nil
}

// ReadFileLimited reads a file after resolving overlay redirects/content once.
// It replaces a separate Size + ReadBytes pair (which did two canonical
// lookups, two stats and an extra open) with one lookup and one
// open/stat/read.
func (o Overlay) ReadFileLimited(absFile AbsFile, maxSize int64) ([]byte, error) {
	overlayFile := o.Get(absFile)

	readOSFile := absFile
	if overlayFile != nil {
		if overlayFile.hasOverriddenContent {
			if maxSize > 0 && int64(len(overlayFile.Content)) > maxSize {
				return nil, fmt.Errorf("file size %d large than %d", len(overlayFile.Content), maxSize)
			}
			return []byte(overlayFile.Content), nil
		}
		if overlayFile.AbsFile != "" {
			readOSFile = overlayFile.AbsFile
		}
	}
	f, err := os.Open(string(readOSFile))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if maxSize > 0 && info.Size() > maxSize {
		return nil, fmt.Errorf("file size %d large than %d", info.Size(), maxSize)
	}
	size := info.Size()
	capSize := 512
	if size > 0 && size < int64(int(^uint(0)>>1)) {
		capSize = int(size) + 1
	}
	data := make([]byte, 0, capSize)
	for {
		if len(data) == cap(data) {
			grown := make([]byte, len(data), cap(data)*2)
			copy(grown, data)
			data = grown
		}
		n, readErr := f.Read(data[len(data):cap(data)])
		data = data[:len(data)+n]
		if readErr != nil {
			if readErr == io.EOF {
				readErr = nil
			}
			return data, readErr
		}
	}
}

type Options struct {
	NoLineDirective bool
	PathMappings    []PathMapping
}

// PROJECT
// GOROOT
// GOPATH
type PathMapping struct {
	From string
	To   string
}

func getPathMapping(path string, mappings []PathMapping) string {
	for _, mapping := range mappings {
		// normalize to forward slashes for cross-platform matching
		normPath := filepath.ToSlash(path)
		normFrom := filepath.ToSlash(mapping.From)
		if !strings.HasPrefix(normPath, normFrom) {
			continue
		}
		if len(normPath) == len(normFrom) {
			return mapping.To
		}
		if normPath[len(normFrom)] != '/' {
			continue
		}
		return mapping.To + normPath[len(normFrom):]
	}
	return path
}

func writeOverlayFileIfChanged(file, lineDirective, content string, fileBuf, expectedBuf []byte) error {
	totalSize := int64(len(lineDirective) + len(content))
	if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() && info.Size() == totalSize {
		same, err := overlayFileContentEquals(file, lineDirective, content, fileBuf, expectedBuf)
		if err != nil {
			return err
		}
		if same {
			return nil
		}
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	writeErr := writeOverlaySegments(f, lineDirective, content)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func writeOverlaySegments(f *os.File, parts ...string) error {
	for _, part := range parts {
		if part == "" {
			continue
		}
		if _, err := f.WriteString(part); err != nil {
			return err
		}
	}
	return nil
}

func overlayFileContentEquals(file, lineDirective, content string, fileBuf, expectedBuf []byte) (bool, error) {
	f, err := os.Open(file)
	if err != nil {
		return false, err
	}
	defer f.Close()
	expected := io.MultiReader(strings.NewReader(lineDirective), strings.NewReader(content))
	for {
		n, readErr := f.Read(fileBuf)
		if n > 0 {
			if _, err := io.ReadFull(expected, expectedBuf[:n]); err != nil {
				if err == io.EOF || err == io.ErrUnexpectedEOF {
					return false, nil
				}
				return false, err
			}
			if !bytes.Equal(fileBuf[:n], expectedBuf[:n]) {
				return false, nil
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				var one [1]byte
				m, err := expected.Read(one[:])
				if m == 0 && (err == io.EOF || err == nil) {
					return true, nil
				}
				return false, nil
			}
			return false, readErr
		}
	}
}

func (o Overlay) MakeGoOverlay(overlayDir string, opts Options) (*GoOverlay, error) {
	noLineDirective := opts.NoLineDirective
	pathMappings := opts.PathMappings

	absOverlayDir, err := filepath.Abs(overlayDir)
	if err != nil {
		return nil, err
	}
	replace := make(Replace, len(o.files))
	madeDirs := make(map[string]bool)
	const compareBufSize = 32 * 1024
	fileBuf := make([]byte, compareBufSize)
	expectedBuf := make([]byte, compareBufSize)
	for absFile, fileOverlay := range o.files {
		if fileOverlay.hasOverriddenContent {
			absFilePath := getPathMapping(string(absFile), pathMappings)
			writeFile := fileutil.RebaseAbsPath(absOverlayDir, absFilePath)
			dir := filepath.Dir(writeFile)
			if !madeDirs[dir] {
				if err := os.MkdirAll(dir, 0755); err != nil {
					return nil, err
				}
				madeDirs[dir] = true
			}
			lineDirective := ""
			if !noLineDirective {
				lineDirective = "//line " + string(absFile) + ":1\n"
			}
			if err := writeOverlayFileIfChanged(writeFile, lineDirective, fileOverlay.Content, fileBuf, expectedBuf); err != nil {
				return nil, err
			}
			replace[AbsFile(filepath.ToSlash(string(absFile)))] = AbsFile(filepath.ToSlash(writeFile))
			continue
		}
		if fileOverlay.AbsFile == "" {
			continue
		}
		replace[AbsFile(filepath.ToSlash(string(absFile)))] = AbsFile(filepath.ToSlash(string(fileOverlay.AbsFile)))
	}
	return &GoOverlay{Replace: replace}, nil
}
