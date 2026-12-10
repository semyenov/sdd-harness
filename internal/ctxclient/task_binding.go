package ctxclient

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// BindSharedTaskID installs a server-issued identity without replacing a concurrent or legacy binding.
func BindSharedTaskID(dir, id string) error {
	if parsed, err := uuid.Parse(id); err != nil || parsed.String() != id {
		return errors.New("invalid shared task identity")
	}
	file, err := os.CreateTemp(dir, ".task-id-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	if _, err = file.WriteString(id + "\n"); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = os.Link(file.Name(), filepath.Join(dir, ".task-id")); err != nil && !os.IsExist(err) {
		return err
	}
	actual, err := SharedTaskID(dir, false)
	if err != nil {
		return err
	}
	if actual != id {
		return errors.New("local task identity conflicts with project binding")
	}
	return nil
}
