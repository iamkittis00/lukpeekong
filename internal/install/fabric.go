package install

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const fabricInheritsFrom = "1.21.1"

func FetchFabricProfile(ctx context.Context, hc *http.Client, baseURL, mc, loader string) ([]byte, error) {
	endpoint := strings.TrimRight(baseURL, "/") + "/v2/versions/loader/" + url.PathEscape(mc) + "/" + url.PathEscape(loader) + "/profile/json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, &UserError{Code: CodeNoNetwork, Err: err}
	}
	req.Header.Set("User-Agent", "lukpeekong-pack/1.0")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, &UserError{Code: CodeNoNetwork, Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &UserError{Code: CodeNoNetwork, Err: fmt.Errorf("http status %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, &UserError{Code: CodeNoNetwork, Err: err}
	}
	if _, err := parseFabricProfile(body); err != nil {
		return nil, err
	}
	return body, nil
}

func parseFabricProfile(data []byte) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
		return nil, &UserError{Code: CodeManifestInvalid, Err: fmt.Errorf("fabric profile is not a json object")}
	}
	var id string
	if err := json.Unmarshal(obj["id"], &id); err != nil || id == "" {
		return nil, &UserError{Code: CodeManifestInvalid, Err: fmt.Errorf("fabric profile has no id")}
	}
	return obj, nil
}

func WriteFabricVersion(p Paths, profileJSON []byte) error {
	obj, err := parseFabricProfile(profileJSON)
	if err != nil {
		return err
	}
	obj["id"] = mustRaw(VersionID)
	if _, ok := obj["inheritsFrom"]; !ok {
		obj["inheritsFrom"] = mustRaw(fabricInheritsFrom)
	}
	args := map[string]json.RawMessage{}
	if raw, ok := obj["arguments"]; ok {
		if err := json.Unmarshal(raw, &args); err != nil || args == nil {
			return &UserError{Code: CodeManifestInvalid, Err: fmt.Errorf("fabric profile arguments invalid")}
		}
	}
	var jvm []json.RawMessage
	if raw, ok := args["jvm"]; ok {
		if err := json.Unmarshal(raw, &jvm); err != nil {
			return &UserError{Code: CodeManifestInvalid, Err: fmt.Errorf("fabric profile jvm arguments invalid")}
		}
	}
	jvm = append(jvm, mustRaw("-Dfabric.addMods="+p.PackModsDir))
	jvmRaw, err := marshalJSON(jvm, false)
	if err != nil {
		return err
	}
	args["jvm"] = bytes.TrimSpace(jvmRaw)
	argsRaw, err := marshalJSON(args, false)
	if err != nil {
		return err
	}
	obj["arguments"] = bytes.TrimSpace(argsRaw)
	out, err := marshalJSON(obj, false)
	if err != nil {
		return err
	}
	dest := filepath.Join(p.MinecraftDir, "versions", VersionID, VersionID+".json")
	return writeFileAtomic(dest, out)
}

func mustRaw(v any) json.RawMessage {
	data, err := marshalJSON(v, false)
	if err != nil {
		panic(err)
	}
	return bytes.TrimSpace(data)
}

func marshalJSON(v any, indent bool) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeFileAtomic(dest string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fsError(err)
	}
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		os.Remove(tmp)
		return fsError(err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return fsError(err)
	}
	return nil
}
