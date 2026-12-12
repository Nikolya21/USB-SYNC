package syncEngine

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
)

const plannerVersion = 1

// ThreeWayRequest содержит полные снимки одного рабочего пространства.
// nil означает, что снимок недоступен. Пустая карта означает пустую папку.
type ThreeWayRequest struct {
	Base, Local, Remote map[string]FileEntry
}

type PlanAction string

const (
	Upload       PlanAction = "upload"
	Download     PlanAction = "download"
	DeleteLocal  PlanAction = "delete_local"
	DeleteRemote PlanAction = "delete_remote"
)

type PlannedChange struct {
	Path   string     `json:"path"`
	Action PlanAction `json:"action"`
}

type PlanConflict struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

type ThreeWayPlan struct {
	Operations []PlannedChange `json:"operations"`
	Conflicts  []PlanConflict  `json:"conflicts"`
}

type plannerFile struct {
	Path   string  `json:"path"`
	Base   *string `json:"base"`
	Local  *string `json:"local"`
	Remote *string `json:"remote"`
}

func fileHash(snapshot map[string]FileEntry, path string) *string {
	entry, ok := snapshot[path]
	if !ok {
		return nil
	}
	hash := hex.EncodeToString(entry.ContentHash[:])
	return &hash
}

func (r ThreeWayRequest) encode() ([]byte, error) {
	if r.Base == nil || r.Local == nil || r.Remote == nil {
		return nil, errors.New("для планирования нужны все три снимка")
	}
	paths := make(map[string]struct{}, len(r.Base))
	for _, snapshot := range []map[string]FileEntry{r.Base, r.Local, r.Remote} {
		for path := range snapshot {
			if !fs.ValidPath(path) || path == "." || strings.ContainsAny(path, "\\:\x00") {
				return nil, fmt.Errorf("некорректный путь в снимке: %q", path)
			}
			paths[path] = struct{}{}
		}
	}
	files := make([]plannerFile, 0, len(paths))
	for path := range paths {
		files = append(files, plannerFile{
			Path:   path,
			Base:   fileHash(r.Base, path),
			Local:  fileHash(r.Local, path),
			Remote: fileHash(r.Remote, path),
		})
	}
	return json.Marshal(struct {
		Version int           `json:"version"`
		Files   []plannerFile `json:"files"`
	}{plannerVersion, files})
}

// BuildSyncPlanCPP запускает планировщик один раз на сеанс. Файлы не изменяются.
func BuildSyncPlanCPP(ctx context.Context, executable string, request ThreeWayRequest) (ThreeWayPlan, error) {
	if !filepath.IsAbs(executable) {
		return ThreeWayPlan{}, errors.New("нужен абсолютный путь к sync-core")
	}
	if err := ctx.Err(); err != nil {
		return ThreeWayPlan{}, err
	}
	input, err := request.encode()
	if err != nil {
		return ThreeWayPlan{}, err
	}
	cmd := exec.CommandContext(ctx, executable)
	configurePlanner(cmd)
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return ThreeWayPlan{}, ctx.Err()
		}
		return ThreeWayPlan{}, fmt.Errorf("sync-core: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return request.decodePlan(output)
}

func (r ThreeWayRequest) decodePlan(data []byte) (ThreeWayPlan, error) {
	var response struct {
		Version int `json:"version"`
		ThreeWayPlan
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return ThreeWayPlan{}, fmt.Errorf("ответ sync-core: %w", err)
	}
	plan := response.ThreeWayPlan
	if response.Version != plannerVersion || plan.Operations == nil || plan.Conflicts == nil ||
		(len(plan.Conflicts) != 0 && len(plan.Operations) != 0) {
		return ThreeWayPlan{}, errors.New("некорректный формат плана sync-core")
	}
	seen := make(map[string]bool)
	checkPath := func(path string) bool {
		_, local := r.Local[path]
		_, remote := r.Remote[path]
		if seen[path] || (!local && !remote) {
			return false
		}
		seen[path] = true
		return true
	}
	for _, op := range plan.Operations {
		if !checkPath(op.Path) {
			return ThreeWayPlan{}, fmt.Errorf("неожиданный или повторный путь: %q", op.Path)
		}
		src, dst := r.Local, r.Remote
		switch op.Action {
		case Upload, DeleteRemote:
		case Download, DeleteLocal:
			src, dst = r.Remote, r.Local
		default:
			return ThreeWayPlan{}, fmt.Errorf("неизвестное действие: %q", op.Action)
		}
		// Нельзя перезаписывать или удалять независимую правку получателя.
		base, hadBase := r.Base[op.Path]
		current, exists := dst[op.Path]
		_, hasSource := src[op.Path]
		copying := op.Action == Upload || op.Action == Download
		if hasSource != copying || exists != hadBase || current.ContentHash != base.ContentHash {
			return ThreeWayPlan{}, fmt.Errorf("операция не соответствует снимкам: %q", op.Path)
		}
	}
	for _, conflict := range plan.Conflicts {
		if !checkPath(conflict.Path) {
			return ThreeWayPlan{}, fmt.Errorf("неожиданный или повторный путь: %q", conflict.Path)
		}
		switch conflict.Kind {
		case "both_created", "both_modified", "delete_modify", "file_directory":
		default:
			return ThreeWayPlan{}, fmt.Errorf("неизвестный конфликт: %q", conflict.Kind)
		}
	}
	return plan, nil
}
