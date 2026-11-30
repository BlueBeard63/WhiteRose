package main

import (
	"encoding/binary"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func localImagePath(raw string) (string, error) {
	if strings.HasPrefix(raw, "file:") {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") || u.RawQuery != "" || u.Fragment != "" {
			return "", errors.New("choose a local image file")
		}
		raw = u.Path
	}
	if !filepath.IsAbs(raw) {
		return "", errors.New("choose an absolute local image path")
	}
	return raw, nil
}

// The root helper launches this reader with the invoking user's credentials.
// It never opens an arbitrary caller-supplied source path as root.
func imageSource(path string, stdout io.Writer) error {
	if os.Geteuid() == 0 {
		return errors.New("image source must run as the invoking user")
	}
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() || fi.Size() <= 0 {
		return errors.New("choose a nonempty regular image file")
	}
	if err := binary.Write(stdout, binary.BigEndian, uint64(fi.Size())); err != nil {
		return err
	}
	_, err = io.CopyN(stdout, in, fi.Size())
	if err != nil {
		return err
	}
	after, err := in.Stat()
	if err != nil {
		return err
	}
	if after.Size() != fi.Size() || !after.ModTime().Equal(fi.ModTime()) {
		return errors.New("image changed while reading")
	}
	return nil
}
