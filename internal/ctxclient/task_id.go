package ctxclient

import (
	"errors"
	"fmt"
	"github.com/google/uuid"
	"io"
	"os"
	"strings"
)

// SharedTaskID читает версионируемый идентификатор происхождения задачи, создавая его только при явном действии совместной работы.
func SharedTaskID(dir string, create bool) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	const name = ".task-id"
	f, err := root.Open(name)
	if errors.Is(err, os.ErrNotExist) && create {
		id := uuid.NewString()
		temp := ".task-id-" + id
		if err = root.WriteFile(temp, []byte(id+"\n"), 0644); err != nil {
			return "", err
		}
		defer func() { _ = root.Remove(temp) }()
		if err = root.Link(temp, name); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
		f, err = root.Open(name)
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 64))
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(raw))
	parsed, err := uuid.Parse(id)
	if err != nil || parsed.String() != id {
		return "", fmt.Errorf("invalid shared task identity")
	}
	return id, nil
}
