package platform

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"rtk-hackaton/forecast-api/internal/forecast"
)

type Store struct {
	file    string
	mu      sync.RWMutex
	history forecast.History
}

func OpenStore(path string) (*Store, error) {
	raw, err := os.ReadFile(path)
	data := forecast.HistoryData{Source: "none"}
	if err == nil {
		if err = json.Unmarshal(raw, &data); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	history, _, err := forecast.NewHistory(data)
	if err != nil {
		return nil, err
	}
	return &Store{file: path, history: history}, nil
}

func (s *Store) Get() forecast.History {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.history
}

func (s *Store) Replace(history forecast.History, raw []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.history.Revision == history.Revision {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(s.file), "forecast-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), s.file); err != nil {
		return err
	}
	s.history = history
	return nil
}
