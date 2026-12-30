package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/igormaneschy/aurelia/internal/runtime"
)

// SaveEditable overlays editable fields onto the config on disk, validates it,
// and writes through the shared encoder; an unreadable, undecodable or invalid
// file is never overwritten, and a missing file starts from defaults.
func SaveEditable(r *runtime.PathResolver, editable EditableConfig) error {
	path := r.AppConfig()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read app config: %w", err)
	}
	cfg, legacyMigrated, err := decodeAppConfig(data, defaultFileConfig(r))
	if err != nil {
		return err
	}
	applyEditableFields(&cfg, editable)
	normalized := normalizeFileConfig(cfg, r, editable.LLMProvider == "" && editable.LLMModel == "")
	preserved := data
	if legacyMigrated {
		preserved = nil
	}
	return writeNormalizedConfig(path, normalized, preserved)
}

// applyEditableFields sets each editor-owned field, including intentional clears.
func applyEditableFields(cfg *fileConfig, e EditableConfig) {
	cfg.DefaultProvider = e.LLMProvider
	cfg.DefaultModel = e.LLMModel
	cfg.STTProvider = e.STTProvider
	cfg.TelegramBotToken = e.TelegramBotToken
	cfg.RichMessages = e.RichMessages
	cfg.TelegramAllowedUserIDs = append([]int64(nil), e.TelegramAllowedUserIDs...)
	cfg.TelegramAllowedGroupIDs = append([]int64(nil), e.TelegramAllowedGroupIDs...)
	cfg.MaxIterations = e.MaxIterations
	cfg.VisionModel = e.VisionModel
	cfg.VisionProvider = e.VisionProvider
	cfg.Providers = editProviders(cfg.Providers, e)
}

// editProviders sets or clears editor-owned keys; anthropic alone owns auth_mode.
func editProviders(existing map[string]ProviderConfig, e EditableConfig) map[string]ProviderConfig {
	providers := make(map[string]ProviderConfig, len(existing)+8)
	for name, pc := range existing {
		providers[name] = pc
	}
	setProviderKey(providers, "anthropic", e.AnthropicAPIKey, e.AnthropicAuthMode)
	setProviderKey(providers, "google", e.GoogleAPIKey, "")
	setProviderKey(providers, "opencode-go", e.OpencodeGoAPIKey, "")
	setProviderKey(providers, "kimi", e.KimiAPIKey, "")
	setProviderKey(providers, "ollama", e.OllamaAPIKey, "")
	setProviderKey(providers, "openrouter", e.OpenRouterAPIKey, "")
	setProviderKey(providers, "zai", e.ZAIAPIKey, "")
	setProviderKey(providers, "alibaba", e.AlibabaAPIKey, "")
	setProviderKey(providers, "groq", e.GroqAPIKey, "")
	return providers
}

func setProviderKey(providers map[string]ProviderConfig, name, apiKey, authMode string) {
	pc := providers[name]
	pc.APIKey = apiKey
	if name == "anthropic" {
		pc.AuthMode = authMode
	}
	if pc == (ProviderConfig{}) {
		delete(providers, name)
		return
	}
	providers[name] = pc
}

// writeNormalizedConfig writes modelled keys from cfg only (case variants
// collapse) and keeps raw keys the model does not own, numbers exact.
func writeNormalizedConfig(path string, cfg fileConfig, original []byte) error {
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode app config: %w", err)
	}
	typed, err := decodeJSONObject(encoded)
	if err != nil {
		return err
	}
	raw := map[string]any{}
	if len(bytes.TrimSpace(original)) > 0 {
		if raw, err = decodeJSONObject(original); err != nil {
			return err
		}
	}
	stripLegacyAliases(raw)
	doc := mergeDocument(raw, typed, reflect.TypeOf(fileConfig{}))
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode app config: %w", err)
	}
	return writeFileAtomic(path, append(out, '\n'))
}

// mergeDocument merges typed keys (case-insensitive) and keeps raw unknown keys.
func mergeDocument(raw, typed any, t reflect.Type) any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	typedObj, ok := typed.(map[string]any)
	if !ok {
		return typed
	}
	rawObj, _ := raw.(map[string]any)
	switch t.Kind() {
	case reflect.Struct:
		return mergeStruct(rawObj, typedObj, t)
	case reflect.Map:
		return mergeMap(rawObj, typedObj, t.Elem())
	default:
		return typed
	}
}

func mergeStruct(rawObj, typedObj map[string]any, t reflect.Type) map[string]any {
	fields := jsonFieldTypes(t)
	out := make(map[string]any, len(typedObj)+len(rawObj))
	canonicalRaw := map[string]any{}
	for _, key := range slices.Sorted(maps.Keys(rawObj)) {
		value := rawObj[key]
		canonical, modelled := fieldName(fields, key)
		if !modelled {
			out[key] = value
			continue
		}
		canonicalRaw[canonical] = mergeRawValue(canonicalRaw[canonical], value)
	}
	for key, value := range typedObj {
		rawValue, present := canonicalRaw[key]
		if empty, isObj := value.(map[string]any); isObj && len(empty) == 0 && !present {
			continue
		}
		if ft, modelled := fields[key]; modelled {
			out[key] = mergeDocument(rawValue, value, ft)
		} else {
			out[key] = value
		}
	}
	return out
}

func mergeMap(rawObj, typedObj map[string]any, elem reflect.Type) map[string]any {
	rawByKey := map[string]any{}
	for _, key := range slices.Sorted(maps.Keys(rawObj)) {
		folded := NormalizeProvider(key)
		rawByKey[folded] = mergeRawValue(rawByKey[folded], rawObj[key])
	}
	out := make(map[string]any, len(typedObj))
	for key, value := range typedObj {
		out[key] = mergeDocument(rawByKey[NormalizeProvider(key)], value, elem)
	}
	for key, rawValue := range rawByKey {
		if _, typed := typedObj[key]; typed {
			continue
		}
		if rawObj, ok := rawValue.(map[string]any); ok {
			if merged, ok := mergeDocument(rawObj, map[string]any{}, elem).(map[string]any); ok && len(merged) > 0 {
				out[key] = merged
			}
		}
	}
	return out
}

// stripLegacyAliases drops legacy-only keys so clearing providers cannot revive them.
func stripLegacyAliases(raw map[string]any) {
	modern := jsonFieldTypes(reflect.TypeOf(fileConfig{}))
	legacy := jsonFieldTypes(reflect.TypeOf(legacyFileConfig{}))
	for key := range raw {
		_, modernKey := fieldName(modern, key)
		_, legacyKey := fieldName(legacy, key)
		if !modernKey && legacyKey {
			delete(raw, key)
		}
	}
}

// mergeRawValue deep-merges case-variant raw objects; later values win.
func mergeRawValue(existing, next any) any {
	em, ok := existing.(map[string]any)
	nm, ok2 := next.(map[string]any)
	if !ok || !ok2 {
		return next
	}
	for key, value := range nm {
		em[key] = mergeRawValue(em[key], value)
	}
	return em
}

func fieldName(fields map[string]reflect.Type, key string) (string, bool) {
	for name := range fields {
		if strings.EqualFold(name, key) {
			return name, true
		}
	}
	return "", false
}

// jsonFieldTypes maps each JSON key a struct models to its Go field type.
func jsonFieldTypes(t reflect.Type) map[string]reflect.Type {
	fields := make(map[string]reflect.Type, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if f.PkgPath != "" || tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			name = f.Name
		}
		fields[name] = f.Type
	}
	return fields
}

func decodeJSONObject(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	out := map[string]any{}
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("decode app config: %w", err)
	}
	return out, nil
}
