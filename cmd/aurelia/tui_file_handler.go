package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/observability"
	"github.com/igormaneschy/aurelia/internal/projectbinding"
	"github.com/igormaneschy/aurelia/internal/runtime"
)

// handleTUIFileList returns persisted generated-file metadata for a session.
func handleTUIFileList(ctx context.Context, a *app, msg ipc.IPCMessage, emit func(ipc.IPCEvent) error) error {
	files := make([]ipc.GeneratedFile, 0)
	root, _ := allowedDownloadRoot(ctx, a, msg.ChatID, int(msg.ThreadID))
	if a != nil && a.runLog != nil {
		runs, err := a.runLog.ListRuns(ctx, msg.ChatID, 30)
		if err != nil {
			return emitSessionError(emit, msg.RequestID, fmt.Sprintf("não foi possível listar ficheiros: %v", err))
		}
		seen := make(map[string]bool)
		for _, run := range runs {
			if msg.UserID != 0 && run.UserID != 0 && run.UserID != msg.UserID {
				continue
			}
			events, err := a.runLog.ListEvents(ctx, run.RunID)
			if err != nil {
				continue
			}
			for _, event := range events {
				if event.Phase != observability.PhaseFileGenerated {
					continue
				}
				var file ipc.GeneratedFile
				if err := json.Unmarshal([]byte(event.MetadataJSON), &file); err != nil || file.Path == "" {
					continue
				}
				if seen[file.Path] || !pathUnderRoot(root, file.Path) {
					continue
				}
				info, statErr := os.Stat(file.Path)
				if statErr != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
					continue
				}
				file.Size = info.Size()
				if strings.TrimSpace(file.ModTime) == "" {
					file.ModTime = info.ModTime().UTC().Format(time.RFC3339)
				}
				seen[file.Path] = true
				files = append(files, file)
				if len(files) >= 50 {
					break
				}
			}
			if len(files) >= 50 {
				break
			}
		}
	}
	body, err := json.Marshal(files)
	if err != nil {
		return emitSessionError(emit, msg.RequestID, "não foi possível codificar a lista de ficheiros")
	}
	if err := emit(ipc.IPCEvent{Type: ipc.EventTypeFileList, Body: string(body), RequestID: msg.RequestID}); err != nil {
		return err
	}
	return emit(ipc.IPCEvent{Type: ipc.EventTypeStreamEnd, Done: true, RequestID: msg.RequestID})
}

// handleTUIFileDownload streams a generated file after validating that it is
// inside the session's project or desktop temp workspace.
func handleTUIFileDownload(ctx context.Context, a *app, msg ipc.IPCMessage, emit func(ipc.IPCEvent) error) error {
	root, err := allowedDownloadRoot(ctx, a, msg.ChatID, int(msg.ThreadID))
	if err != nil {
		return emitSessionError(emit, msg.RequestID, err.Error())
	}
	path, size, err := validateDownloadPath(root, msg.Path)
	if err != nil {
		return emitSessionError(emit, msg.RequestID, err.Error())
	}
	file, err := os.Open(path)
	if err != nil {
		return emitSessionError(emit, msg.RequestID, fmt.Sprintf("não foi possível abrir o ficheiro: %v", err))
	}
	return streamTUIFileDownload(ctx, file, msg, path, size, emit)
}

func streamTUIFileDownload(ctx context.Context, file io.ReadCloser, msg ipc.IPCMessage, path string, size int64, emit func(ipc.IPCEvent) error) (retErr error) {
	closed := false
	closeFile := func() error {
		if closed {
			return nil
		}
		closed = true
		return sanitizeCloseError(file.Close())
	}
	defer func() {
		if closeErr := closeFile(); closeErr != nil {
			closeErr = fmt.Errorf("não foi possível fechar o ficheiro: %w", closeErr)
			if retErr == nil {
				retErr = closeErr
			} else {
				retErr = errors.Join(retErr, closeErr)
			}
		}
	}()

	startBody, err := json.Marshal(ipc.FileStartPayload{Path: path, Name: filepath.Base(path), Size: size})
	if err != nil {
		return emitSessionError(emit, msg.RequestID, "não foi possível preparar o download")
	}
	if err := emit(ipc.IPCEvent{Type: ipc.EventTypeFileStart, Body: string(startBody), RequestID: msg.RequestID}); err != nil {
		return err
	}

	if err := emitFileChunks(ctx, file, msg, emit); err != nil {
		return err
	}

	if err := closeFile(); err != nil {
		return emitSessionError(emit, msg.RequestID, fmt.Sprintf("não foi possível fechar o ficheiro: %v", err))
	}

	endBody, err := json.Marshal(ipc.FileEndPayload{Path: path, Size: size})
	if err != nil {
		return emitSessionError(emit, msg.RequestID, "não foi possível terminar o download")
	}
	return emit(ipc.IPCEvent{Type: ipc.EventTypeFileEnd, Body: string(endBody), RequestID: msg.RequestID})
}

// sanitizeCloseError keeps the useful close cause while exposing only the
// file basename, matching the attachment error policy.
func sanitizeCloseError(err error) error {
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) {
		return err
	}
	sanitized := &os.PathError{Op: pathErr.Op, Err: pathErr.Err}
	if pathErr.Path != "" {
		sanitized.Path = filepath.Base(pathErr.Path)
	}
	return sanitized
}

func emitFileChunks(ctx context.Context, file io.Reader, msg ipc.IPCMessage, emit func(ipc.IPCEvent) error) error {
	buffer := make([]byte, ipc.FileChunkBytes)
	seq := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := file.Read(buffer)
		if n > 0 {
			seq++
			chunkBody, err := json.Marshal(ipc.FileChunkPayload{
				Seq:  seq,
				Data: base64.StdEncoding.EncodeToString(buffer[:n]),
			})
			if err != nil {
				return err
			}
			if err := emit(ipc.IPCEvent{Type: ipc.EventTypeFileChunk, Body: string(chunkBody), RequestID: msg.RequestID}); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return emitSessionError(emit, msg.RequestID, fmt.Sprintf("erro ao ler o ficheiro: %v", readErr))
		}
	}
}

func allowedDownloadRoot(ctx context.Context, a *app, chatID int64, threadID int) (string, error) {
	if a != nil && a.bindings != nil {
		resolved, err := a.bindings.Resolve(ctx, projectbinding.ConversationKey{ChatID: chatID, ThreadID: threadID})
		if err == nil && resolved != nil && resolved.Binding != nil && resolved.Binding.CWD != "" {
			return resolved.Binding.CWD, nil
		}
	}
	if ipc.IsReservedTUIID(chatID) {
		return runtime.DesktopTempDir(chatID)
	}
	return "", fmt.Errorf("sem projeto ou workspace temporário para esta sessão")
}

func pathUnderRoot(root, path string) bool {
	if root == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func validateDownloadPath(root, requested string) (string, int64, error) {
	if root == "" || requested == "" {
		return "", 0, fmt.Errorf("caminho inválido")
	}
	evalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", 0, fmt.Errorf("workspace indisponível: %v", err)
	}
	abs, err := filepath.Abs(requested)
	if err != nil {
		return "", 0, fmt.Errorf("caminho inválido: %v", err)
	}
	evalPath, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", 0, fmt.Errorf("ficheiro não encontrado: %v", err)
	}
	rel, err := filepath.Rel(evalRoot, evalPath)
	if err != nil || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", 0, fmt.Errorf("ficheiro fora do projeto ou workspace temporário")
	}
	info, err := os.Stat(evalPath)
	if err != nil {
		return "", 0, fmt.Errorf("ficheiro não encontrado: %v", err)
	}
	if !info.Mode().IsRegular() {
		return "", 0, fmt.Errorf("o caminho não é um ficheiro regular")
	}
	if info.Size() <= 0 || info.Size() > ipc.MaxDownloadBytes {
		return "", 0, fmt.Errorf("ficheiro com tamanho inválido (%d bytes)", info.Size())
	}
	return evalPath, info.Size(), nil
}
