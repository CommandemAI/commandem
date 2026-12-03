package missionevidence

import (
	"encoding/binary"
	"errors"
	"io"
)

const maxMP4Boxes = 4096

var errInvalidMP4 = errors.New("Mission recording is not a complete supported MP4")

// validateMP4 checks the structure of normal (unfragmented) MP4 captures and
// finds a video track. It deliberately does not decode media samples.
func validateMP4(file io.ReaderAt, size int64) error {
	p := mp4Parser{file: file}
	var brand, media, video bool
	err := p.boxes(0, size, func(kind string, start, end int64) error {
		switch kind {
		case "ftyp":
			if brand || start != 8 || end-start < 8 || (end-start)%4 != 0 || end-start > 4096 {
				return errInvalidMP4
			}
			var major [4]byte
			if _, err := file.ReadAt(major[:], start); err != nil {
				return errInvalidMP4
			}
			switch string(major[:]) {
			case "isom", "iso2", "iso4", "iso5", "iso6", "mp41", "mp42", "avc1":
				brand = true
			default:
				return errInvalidMP4
			}
		case "mdat":
			media = media || end > start
		case "moof":
			return errInvalidMP4
		case "moov":
			return p.movie(start, end, &video)
		}
		return nil
	})
	if err != nil || !brand || !media || !video {
		return errInvalidMP4
	}
	return nil
}

type mp4Parser struct {
	file  io.ReaderAt
	count int
}

func (p *mp4Parser) boxes(offset, end int64, visit func(string, int64, int64) error) error {
	for offset < end {
		p.count++
		var header [16]byte
		if p.count > maxMP4Boxes || end-offset < 8 {
			return errInvalidMP4
		}
		if _, err := p.file.ReadAt(header[:8], offset); err != nil {
			return errInvalidMP4
		}
		length, headerSize := uint64(binary.BigEndian.Uint32(header[:4])), uint64(8)
		if length == 1 {
			if end-offset < 16 {
				return errInvalidMP4
			}
			if _, err := p.file.ReadAt(header[8:], offset+8); err != nil {
				return errInvalidMP4
			}
			length, headerSize = binary.BigEndian.Uint64(header[8:]), 16
		}
		if length < headerSize || length > uint64(end-offset) {
			return errInvalidMP4
		}
		next := offset + int64(length)
		if err := visit(string(header[4:8]), offset+int64(headerSize), next); err != nil {
			return err
		}
		offset = next
	}
	return nil
}

func (p *mp4Parser) movie(start, end int64, video *bool) error {
	return p.boxes(start, end, func(kind string, start, end int64) error {
		if kind == "mvex" {
			return errInvalidMP4
		}
		if kind != "trak" {
			return nil
		}
		return p.boxes(start, end, func(kind string, start, end int64) error {
			if kind != "mdia" {
				return nil
			}
			return p.boxes(start, end, func(kind string, start, end int64) error {
				if kind != "hdlr" {
					return nil
				}
				var handler [4]byte
				if end-start < 24 {
					return errInvalidMP4
				}
				if _, err := p.file.ReadAt(handler[:], start+8); err != nil {
					return errInvalidMP4
				}
				*video = *video || string(handler[:]) == "vide"
				return nil
			})
		})
	})
}
