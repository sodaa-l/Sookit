package browser

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const (
	// PackagedManifestDescription is the description written into the
	// installed com.sookit.browser.json (see packaging/com.sookit.browser.json).
	PackagedManifestDescription = "Sookit Chrome browser bridge"
	// SourceManifestDescription is the description used by the source layout.
	SourceManifestDescription = "Sookit development browser bridge"
)

// Layout describes where the browser bridge files live for the two supported
// runtime shapes:
//
//	packaged (Frozen):   <exe dir>/browser-extension
//	                     <exe dir>/com.sookit.browser.json
//	                     <exe dir>/sookit-native-host.exe
//	source (!Frozen):    <project root>/browser-extension
//	                     <project root>/build/browser-bridge/com.sookit.browser.json
//	                     <project root>/build/browser-bridge/sookit-native-host/sookit-native-host.exe
//	                     <...>/sookit-native-host/source-launch.json
//
// The layout is computed purely from the fields; no filesystem access is
// needed until a caller inspects a path.
type Layout struct {
	// Frozen selects the packaged layout (files beside Sookit.exe).
	Frozen bool
	// Executable is the packaged Sookit.exe path. Empty falls back to the
	// current executable.
	Executable string
	// ProjectRoot is the source checkout root. Empty falls back to the current
	// working directory.
	ProjectRoot string
}

func absoluteClean(path string) string {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	return filepath.Clean(path)
}

func (l Layout) baseDir() string {
	if l.Frozen {
		executable := l.Executable
		if executable == "" {
			if current, err := os.Executable(); err == nil {
				executable = current
			}
		}
		if executable == "" {
			executable = "."
		}
		return filepath.Dir(absoluteClean(executable))
	}
	root := l.ProjectRoot
	if root == "" {
		if working, err := os.Getwd(); err == nil {
			root = working
		}
	}
	if root == "" {
		root = "."
	}
	return absoluteClean(root)
}

// ProjectRootDir returns the absolute project root in the source layout.
func (l Layout) ProjectRootDir() string {
	return l.baseDir()
}

// ExtensionDir returns the unpacked Chrome extension directory.
func (l Layout) ExtensionDir() string {
	return filepath.Join(l.baseDir(), "browser-extension")
}

// HostManifestPath returns the Chrome Native Messaging host manifest path for
// the current layout.
func (l Layout) HostManifestPath() string {
	if l.Frozen {
		return filepath.Join(l.baseDir(), HostName+".json")
	}
	return filepath.Join(l.baseDir(), "build", "browser-bridge", HostName+".json")
}

// HostExecutablePath returns the host executable the manifest must reference:
// <exe dir>/sookit-native-host.exe when packaged, or
// <manifest dir>/sookit-native-host/sookit-native-host.exe from source.
func (l Layout) HostExecutablePath() string {
	manifestDir := filepath.Dir(l.HostManifestPath())
	if l.Frozen {
		return filepath.Join(manifestDir, HostExecutableName)
	}
	return filepath.Join(manifestDir, "sookit-native-host", HostExecutableName)
}

// SourceLaunchPath returns source-launch.json next to the source host
// executable (only consulted by the source layout).
func (l Layout) SourceLaunchPath() string {
	return filepath.Join(filepath.Dir(l.HostExecutablePath()), "source-launch.json")
}

// HostManifest is the Chrome Native Messaging host manifest content.
type HostManifest struct {
	Name           string   `json:"name"`
	Description    string   `json:"description,omitempty"`
	Path           string   `json:"path"`
	Type           string   `json:"type"`
	AllowedOrigins []string `json:"allowed_origins"`
}

// NewHostManifest builds the expected manifest content for hostExecutable.
// Chrome only allows the single pinned extension origin and requires stdio.
func NewHostManifest(hostExecutable, description string) HostManifest {
	return HostManifest{
		Name:           HostName,
		Description:    description,
		Path:           hostExecutable,
		Type:           "stdio",
		AllowedOrigins: []string{ExtensionOrigin},
	}
}

// NewHostManifest builds the expected manifest for this layout, pointing at
// HostExecutablePath() (absolute, so Chrome and diagnostics agree regardless
// of the manifest directory).
func (l Layout) NewHostManifest() HostManifest {
	description := PackagedManifestDescription
	if !l.Frozen {
		description = SourceManifestDescription
	}
	return NewHostManifest(l.HostExecutablePath(), description)
}

func writeIndentedJSON(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, 10)
	return os.WriteFile(path, data, 0o644)
}

// WriteHostManifest writes an explicit host manifest (registration/build
// tooling only; Diagnose never calls it).
func WriteHostManifest(path string, manifest HostManifest) error {
	if manifest.Name != HostName {
		return errors.New("本机桥接清单名称错误")
	}
	return writeIndentedJSON(path, manifest)
}

// WriteSourceLaunchConfig writes the frozen source launch description used by
// the Go native host's DefaultAppCommand.
func WriteSourceLaunchConfig(path string, config SourceLaunchConfig) error {
	if len(config.Command) == 0 {
		return errors.New("源码启动配置的 command 无效")
	}
	return writeIndentedJSON(path, config)
}

// decodeConfigJSON decodes one JSON document with UseNumber and rejects trailing
// non-whitespace content (mirroring Python json.loads for manifests/configs).
func decodeConfigJSON(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("存在多余内容")
	}
	return value, nil
}
