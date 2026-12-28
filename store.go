package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/craft-workshop-experience-booking-page/internal/workshop"
)

// Store keeps the booking book in memory and in one plain JSON file.
//
// Every change is made on a copy, written to a temporary file, renamed over the
// old file, and only then becomes the book. So a refused change, a full disk or
// a crash leaves both the file and the screen on the last good version.
type Store struct {
	mu   sync.RWMutex
	path string
	raw  []byte // exactly what the file holds, or nil before the first save
	book *workshop.Book
}

// OpenStore loads the data file, or starts an empty book if there is none yet.
// The file is not created until something is saved.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, book: workshop.New()}
	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file: %w", err)
	}
	if s.book, err = decodeBook(raw); err == nil {
		err = s.book.Check()
	}
	if err != nil {
		return nil, fmt.Errorf("the data file %s cannot be used: %w", absolute, err)
	}
	s.raw = raw
	return s, nil
}

func decodeBook(raw []byte) (*workshop.Book, error) {
	b := &workshop.Book{}
	if err := json.Unmarshal(raw, b); err != nil {
		return nil, err
	}
	if b.Version != 1 {
		return nil, fmt.Errorf("it says version %d, and this tool reads version 1", b.Version)
	}
	return b, nil
}

// Path is where the data file lives.
func (s *Store) Path() string { return s.path }

// Read runs fn on the book under a read lock.
func (s *Store) Read(fn func(b *workshop.Book)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.book)
}

// Do makes one change and saves it. The lock is held across the check and the
// save, so two people taking the last place at once cannot both get it.
func (s *Store) Do(op workshop.Op, e workshop.Env) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, err := json.Marshal(s.book)
	if err != nil {
		return fmt.Errorf("could not copy the book: %w", err)
	}
	next, err := decodeBook(current)
	if err != nil {
		return fmt.Errorf("could not copy the book: %w", err)
	}
	if err := op.Apply(next, e); err != nil {
		return err
	}

	// A second copy of the tool on the same file would overwrite bookings.
	onDisk, err := os.ReadFile(s.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return saveError{fmt.Errorf("could not read the data file before saving: %w", err)}
	}
	if !bytes.Equal(onDisk, s.raw) {
		return saveError{errors.New("the data file was changed or removed by something else, perhaps a second copy of this tool. Nothing was saved. Close the other copy and restart this one")}
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return saveError{fmt.Errorf("could not encode the book: %w", err)}
	}
	if err := writeAtomically(s.path, raw); err != nil {
		return saveError{err}
	}
	s.book, s.raw = next, raw
	return nil
}

// saveError is a failure of the disk, not of what the maker typed.
type saveError struct{ error }

// writeAtomically writes a temporary file beside the target, flushes it, and
// renames it into place. It is readable by its owner only: it holds guests'
// names, phone numbers and payments.
func writeAtomically(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*") // created with 0600
	if err != nil {
		return fmt.Errorf("could not write beside the data file: %w", err)
	}
	defer os.Remove(tmp.Name()) // harmless once the rename has happened
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write the data file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush the data file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close the data file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("could not replace the data file: %w", err)
	}
	return nil
}
