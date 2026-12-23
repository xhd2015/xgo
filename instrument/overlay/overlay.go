package overlay

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/xhd2015/xgo/support/fileutil"
)

type AbsFile string

// serves as an in-memory FS
type Overlay map[AbsFile]*FileOverlay

type FileOverlay struct {
	AbsFile AbsFile
	Content string

	hasOverriddenContent bool
}

func MakeOverlay() Overlay {
	return make(Overlay)
}

// absFileKey is the single identity used inside Overlay.
// Paths are kept in native filepath form (no ToSlash) so lookups match
// package-load AbsPaths on Windows, and EvalSymlinks so /var and
// /private/var on macOS share one entry. Callers may pass either spelling;
// Get/Override always store and look up under this key.
func absFileKey(file AbsFile) AbsFile {
	path := filepath.FromSlash(string(file))
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return AbsFile(path)
}

func (o Overlay) OverrideFile(absFile AbsFile, targetFile AbsFile) {
	o[absFileKey(absFile)] = &FileOverlay{
		AbsFile: absFileKey(targetFile),
	}
}

func (o Overlay) OverrideContent(absFile AbsFile, content string) {
	// Replaces any prior file redirect for the same identity, so a later
	// instrumented content mapping cannot leave an uninstrumented alias behind.
	o[absFileKey(absFile)] = &FileOverlay{
		Content:              content,
		hasOverriddenContent: true,
	}
}

func (o Overlay) Get(absFile AbsFile) *FileOverlay {
	return o[absFileKey(absFile)]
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
	replace := make(Replace, len(o))
	madeDirs := make(map[string]bool)
	const compareBufSize = 32 * 1024
	fileBuf := make([]byte, compareBufSize)
	expectedBuf := make([]byte, compareBufSize)
	for absFile, fileOverlay := range o {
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
