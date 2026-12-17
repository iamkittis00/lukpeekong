package install

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/Tnze/go-mc/nbt"
)

type serversFile struct {
	root    map[string]nbt.RawMessage
	servers []map[string]nbt.RawMessage
}

func nbtString(s string) nbt.RawMessage {
	data := make([]byte, 2+len(s))
	binary.BigEndian.PutUint16(data, uint16(len(s)))
	copy(data[2:], s)
	return nbt.RawMessage{Type: nbt.TagString, Data: data}
}

func entryString(entry map[string]nbt.RawMessage, key string) string {
	raw, ok := entry[key]
	if !ok || raw.Type != nbt.TagString {
		return ""
	}
	var s string
	if err := raw.Unmarshal(&s); err != nil {
		return ""
	}
	return s
}

func parseServers(data []byte) (*serversFile, error) {
	var root map[string]nbt.RawMessage
	if err := nbt.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	if root == nil {
		root = map[string]nbt.RawMessage{}
	}
	f := &serversFile{root: root}
	if raw, ok := root["servers"]; ok {
		if raw.Type != nbt.TagList {
			return nil, errors.New("servers is not a list")
		}
		if err := raw.Unmarshal(&f.servers); err != nil {
			return nil, err
		}
	}
	return f, nil
}

func (f *serversFile) encode() ([]byte, error) {
	if f.servers == nil {
		f.servers = []map[string]nbt.RawMessage{}
	}
	var listBuf bytes.Buffer
	enc := nbt.NewEncoder(&listBuf)
	enc.NetworkFormat(true)
	if err := enc.Encode(f.servers, ""); err != nil {
		return nil, err
	}
	data := listBuf.Bytes()[1:]
	f.root["servers"] = nbt.RawMessage{Type: nbt.TagList, Data: data}
	return nbt.Marshal(f.root)
}

func loadServers(path string) (*serversFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &serversFile{root: map[string]nbt.RawMessage{}}, nil
		}
		return nil, fsError(err)
	}
	f, perr := parseServers(data)
	if perr == nil {
		return f, nil
	}
	backup := fmt.Sprintf("%s.broken-%d", path, time.Now().Unix())
	if err := os.Rename(path, backup); err != nil {
		return nil, fsError(err)
	}
	return &serversFile{root: map[string]nbt.RawMessage{}}, nil
}

func UpsertServer(serversDatPath, name, address, previousAddress string) error {
	f, err := loadServers(serversDatPath)
	if err != nil {
		return err
	}
	idx := -1
	if previousAddress != "" {
		for i, e := range f.servers {
			if entryString(e, "ip") == previousAddress {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		for i, e := range f.servers {
			if entryString(e, "ip") == address {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		for i, e := range f.servers {
			if entryString(e, "name") == name {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		f.servers = append(f.servers, map[string]nbt.RawMessage{})
		idx = len(f.servers) - 1
	}
	f.servers[idx]["name"] = nbtString(name)
	f.servers[idx]["ip"] = nbtString(address)
	data, err := f.encode()
	if err != nil {
		return err
	}
	return writeFileAtomic(serversDatPath, data)
}

func RemoveServer(serversDatPath, address string) error {
	data, err := os.ReadFile(serversDatPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fsError(err)
	}
	f, err := parseServers(data)
	if err != nil {
		return nil
	}
	kept := make([]map[string]nbt.RawMessage, 0, len(f.servers))
	for _, e := range f.servers {
		if entryString(e, "ip") != address {
			kept = append(kept, e)
		}
	}
	if len(kept) == len(f.servers) {
		return nil
	}
	f.servers = kept
	out, err := f.encode()
	if err != nil {
		return err
	}
	return writeFileAtomic(serversDatPath, out)
}
