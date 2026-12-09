package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/projectbinding"
	"github.com/igormaneschy/aurelia/internal/runtime"
)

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
	defer file.Close()

	startBody, err := json.Marshal(ipc.FileStartPayload{Path: path, Name: filepath.Base(path), Size: size})
	if err != nil {
		return emitSessionError(emit, msg.RequestID, "não foi possível preparar o download")
	}
	if err := emit(ipc.IPCEvent{Type: ipc.EventTypeFileStart, Body: string(startBody), RequestID: msg.RequestID}); err != nil {
		return err
	}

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
			break
		}
		if readErr != nil {
			return emitSessionError(emit, msg.RequestID, fmt.Sprintf("erro ao ler o ficheiro: %v", readErr))
		}
	}

	endBody, err := json.Marshal(ipc.FileEndPayload{Path: path, Size: size})
	if err != nil {
		return emitSessionError(emit, msg.RequestID, "não foi possível terminar o download")
	}
	return emit(ipc.IPCEvent{Type: ipc.EventTypeFileEnd, Body: string(endBody), RequestID: msg.RequestID})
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
