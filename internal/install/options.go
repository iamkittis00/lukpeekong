package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
)

const resourcePacksPrefix = "resourcePacks:"

func marshalPackList(packs []string) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(packs); err != nil {
		return "", err
	}
	return strings.TrimRight(buf.String(), "\n"), nil
}

func EnsureResourcePacks(optionsPath string, packFiles []string) error {
	wanted := make([]string, 0, len(packFiles))
	for _, name := range packFiles {
		wanted = append(wanted, "file/"+name)
	}
	data, err := os.ReadFile(optionsPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return fsError(err)
		}
		list, merr := marshalPackList(append([]string{"vanilla"}, wanted...))
		if merr != nil {
			return merr
		}
		return writeFileAtomic(optionsPath, []byte(resourcePacksPrefix+list+"\n"))
	}
	text := string(data)
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	lines := strings.Split(text, "\n")
	idx := -1
	for i, line := range lines {
		if strings.HasPrefix(line, resourcePacksPrefix) {
			idx = i
			break
		}
	}
	if idx < 0 {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += eol
		}
		list, merr := marshalPackList(append([]string{"vanilla"}, wanted...))
		if merr != nil {
			return merr
		}
		return writeFileAtomic(optionsPath, []byte(text+resourcePacksPrefix+list+eol))
	}
	line := lines[idx]
	cr := ""
	if strings.HasSuffix(line, "\r") {
		cr = "\r"
		line = strings.TrimSuffix(line, "\r")
	}
	var current []string
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, resourcePacksPrefix)), &current); err != nil {
		return errors.New("options.txt: resourcePacks is not a valid list")
	}
	have := make(map[string]bool, len(current))
	for _, c := range current {
		have[c] = true
	}
	changed := false
	for _, w := range wanted {
		if !have[w] {
			have[w] = true
			current = append(current, w)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	list, err := marshalPackList(current)
	if err != nil {
		return err
	}
	lines[idx] = resourcePacksPrefix + list + cr
	return writeFileAtomic(optionsPath, []byte(strings.Join(lines, "\n")))
}
