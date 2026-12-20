package queue

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// completedRecord is one completed_tasks.json entry. extra preserves unknown
// top-level fields read from older/future files so a read-modify-write never
// drops them.
type completedRecord struct {
	taskID     string
	taskType   TaskType
	title      string
	outputPath string
	metadata   map[string]any
	extra      map[string]json.RawMessage
}

func newCompletedRecord(snap TaskSnapshot) *completedRecord {
	return &completedRecord{
		taskID:     snap.TaskID,
		taskType:   snap.TaskType,
		title:      snap.Title,
		outputPath: snap.OutputPath,
		metadata:   cloneMetadata(snap.Metadata),
		extra:      map[string]json.RawMessage{},
	}
}

func completedSnapshot(rec *completedRecord) TaskSnapshot {
	snap := TaskSnapshot{
		TaskID:     rec.taskID,
		TaskType:   rec.taskType,
		Title:      rec.title,
		Status:     TaskStatusCompleted,
		Progress:   100,
		OutputPath: rec.outputPath,
		OutputDir:  metadataString(rec.metadata, "out_dir"),
		Metadata:   cloneMetadata(rec.metadata),
		Channel:    metadataString(rec.metadata, "channel"),
		Duration:   metadataDuration(rec.metadata),
		CoverURL:   metadataString(rec.metadata, "cover_url"),
	}
	if rec.outputPath != "" {
		snap.OutputFiles = []string{rec.outputPath}
	}
	return snap
}

// backupCorruptCompleted mirrors the old behaviour: a file that is not valid
// JSON is moved to completed_tasks.json.bak and the manager starts empty, so
// the old records are not silently destroyed.
func (m *Manager) backupCorruptCompleted() {
	backup := m.completedFile + ".bak"
	if err := os.Rename(m.completedFile, backup); err == nil {
		return
	}
	// If rename cannot replace an existing backup (e.g. on a locked file),
	// fall back to copying the corrupt bytes and removing the original.
	if data, err := os.ReadFile(m.completedFile); err == nil {
		if err := os.WriteFile(backup, data, 0o644); err == nil {
			_ = os.Remove(m.completedFile)
		}
	}
}

func (m *Manager) loadCompletedLocked() {
	data, err := os.ReadFile(m.completedFile)
	if err != nil {
		return
	}
	var rawItems []json.RawMessage
	if err := json.Unmarshal(data, &rawItems); err != nil {
		m.backupCorruptCompleted()
		return
	}

	for _, rawItem := range rawItems {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(rawItem, &obj); err != nil || obj == nil {
			continue
		}
		var id string
		if raw, ok := obj["task_id"]; !ok || json.Unmarshal(raw, &id) != nil || !safeTaskID(id) {
			continue
		}
		var typ string
		if raw, ok := obj["task_type"]; !ok || json.Unmarshal(raw, &typ) != nil || typ == "" {
			continue
		}
		var title string
		if raw, ok := obj["title"]; ok {
			if json.Unmarshal(raw, &title) != nil {
				continue
			}
		}
		var outputPath string
		if raw, ok := obj["output_path"]; ok {
			if json.Unmarshal(raw, &outputPath) != nil {
				continue
			}
		}
		metadata := map[string]any{}
		if raw, ok := obj["metadata"]; ok && strings.TrimSpace(string(raw)) != "null" {
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber()
			var mm map[string]any
			if err := dec.Decode(&mm); err != nil {
				continue
			}
			if mm != nil {
				metadata = mm
			}
		}
		if cover, err := os.ReadFile(filepath.Join(m.coverDir, id+".jpg")); err == nil {
			metadata["cover_data"] = cover
		}
		if outputPath == "" {
			outputPath = fallbackOutputPath(metadata)
		}
		extra := map[string]json.RawMessage{}
		for key, value := range obj {
			switch key {
			case "task_id", "task_type", "title", "output_path", "metadata":
			default:
				extra[key] = append(json.RawMessage(nil), value...)
			}
		}
		rec := &completedRecord{
			taskID: id, taskType: TaskType(typ), title: title,
			outputPath: outputPath, metadata: metadata, extra: extra,
		}
		if existing, ok := m.completedByID[id]; ok {
			for i, r := range m.completed {
				if r == existing {
					m.completed[i] = rec
					break
				}
			}
		} else {
			m.completed = append(m.completed, rec)
		}
		m.completedByID[id] = rec
	}
}

// prepareMetadataForSave returns a JSON-ready copy of metadata: binary
// cover_data is written to <CoverDir>/<task_id>.jpg and omitted from JSON, and
// any other []byte values are omitted, matching the old _task_to_dict.
func (m *Manager) prepareMetadataForSave(rec *completedRecord) (map[string]any, error) {
	meta := make(map[string]any, len(rec.metadata))
	for key, value := range rec.metadata {
		if b, ok := value.([]byte); ok {
			if key == "cover_data" && len(b) > 0 && safeTaskID(rec.taskID) {
				_ = os.MkdirAll(m.coverDir, 0o755)
				_ = os.WriteFile(filepath.Join(m.coverDir, rec.taskID+".jpg"), b, 0o644)
			}
			continue
		}
		meta[key] = value
	}
	return meta, nil
}

// marshalCompletedRecord builds a compact JSON object in the legacy field
// order, keeping unknown top-level fields verbatim after the known ones.
func (m *Manager) marshalCompletedRecord(rec *completedRecord) ([]byte, error) {
	meta, err := m.prepareMetadataForSave(rec)
	if err != nil {
		return nil, err
	}
	metaJSON, err := marshalCompactJSON(meta)
	if err != nil {
		return nil, err
	}
	taskID, err := marshalCompactJSON(rec.taskID)
	if err != nil {
		return nil, err
	}
	taskType, err := marshalCompactJSON(string(rec.taskType))
	if err != nil {
		return nil, err
	}
	title, err := marshalCompactJSON(rec.title)
	if err != nil {
		return nil, err
	}
	outputPath, err := marshalCompactJSON(rec.outputPath)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString(`{"task_id":`)
	buf.Write(taskID)
	buf.WriteString(`,"task_type":`)
	buf.Write(taskType)
	buf.WriteString(`,"title":`)
	buf.Write(title)
	buf.WriteString(`,"output_path":`)
	buf.Write(outputPath)
	buf.WriteString(`,"metadata":`)
	buf.Write(metaJSON)
	if len(rec.extra) > 0 {
		keys := make([]string, 0, len(rec.extra))
		for k := range rec.extra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			keyJSON, err := marshalCompactJSON(k)
			if err != nil {
				return nil, err
			}
			buf.WriteByte(',')
			buf.Write(keyJSON)
			buf.WriteByte(':')
			buf.Write(rec.extra[k])
		}
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func (m *Manager) saveCompletedLocked() error {
	items := make([]json.RawMessage, 0, len(m.completed))
	for _, rec := range m.completed {
		raw, err := m.marshalCompletedRecord(rec)
		if err != nil {
			return err
		}
		items = append(items, raw)
	}
	data, err := marshalIndentJSON(items)
	if err != nil {
		return err
	}
	return writeFileAtomic(m.completedFile, data, 0o644)
}

// marshalCompactJSON encodes without HTML escaping (matching Python's
// json.dump(ensure_ascii=False)) and without a trailing newline.
func marshalCompactJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func marshalIndentJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// writeFileAtomic creates a uniquely named temporary file in the destination
// directory, flushes it, then renames it over the target. Callers serialize
// writes with the Manager mutex, so no stale snapshot can overwrite a newer
// one.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if path == "" {
		return errors.New("queue: empty persistence path")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(perm); err != nil {
		// Windows only supports the read-only bit through Chmod; ignore errors.
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("queue: 原子写入 %s 失败: %w", path, err)
	}
	return nil
}
