package guidefile

import (
	"encoding/binary"
	"errors"
)

const (
	hashBytes     = 6
	spotHashBytes = 3
)

// Spot is a place in the book that the guide points at, as packed in `text.spots`.
type Spot struct {
	At      int64
	Letters int64
	After   uint32
	Before  uint32
	Flags   byte
}

// Landmark is a window of 60 letters that occurs once in the book.
type Landmark struct {
	At   int64
	Hash uint64
}

var errFormat = errors.New("packed data")

type packReader struct {
	data []byte
	at   int
}

func (r *packReader) more() bool { return r.at < len(r.data) }

func (r *packReader) varint() (int64, error) {
	var value, scale int64 = 0, 1
	for size := 0; size < 5; size++ {
		b, err := r.uint(1)
		if err != nil {
			return 0, err
		}
		value += int64(b&0x7f) * scale
		if b < 0x80 {
			return value, nil
		}
		scale *= 0x80
	}
	return 0, formatError("a number is too long")
}

func (r *packReader) uint(size int) (uint64, error) {
	if r.at+size > len(r.data) {
		return 0, formatError("the data ends too early")
	}
	var value uint64
	for _, b := range r.data[r.at : r.at+size] {
		value = value<<8 | uint64(b)
	}
	r.at += size
	return value, nil
}

type packedError struct{ message string }

func (e *packedError) Error() string        { return e.message }
func (e *packedError) Is(target error) bool { return target == errFormat }

func formatError(message string) error { return &packedError{message} }

func unpackLandmarks(packed []byte, letters int64) ([]Landmark, error) {
	r := packReader{data: packed}
	var marks []Landmark
	seen := make(map[uint64]struct{})
	var at int64
	for r.more() {
		if len(marks) == landmarksMax {
			return nil, formatError("too many landmarks")
		}
		step, err := r.varint()
		if err != nil {
			return nil, err
		}
		if step == 0 && len(marks) > 0 {
			return nil, formatError("two landmarks share a place")
		}
		at += step
		hash, err := r.uint(hashBytes)
		if err != nil {
			return nil, err
		}
		if at+windowLetters > letters {
			return nil, formatError("a landmark is outside the text")
		}
		if _, dup := seen[hash]; dup {
			return nil, formatError("two landmarks share a hash")
		}
		seen[hash] = struct{}{}
		marks = append(marks, Landmark{At: at, Hash: hash})
	}
	return marks, nil
}

func unpackSpots(packed []byte, letters int64) ([]Spot, error) {
	r := packReader{data: packed}
	var spots []Spot
	var at int64
	for r.more() {
		if len(spots) == spotsMax {
			return nil, formatError("too many spots")
		}
		step, err := r.varint()
		if err != nil {
			return nil, err
		}
		at += step
		count, err := r.varint()
		if err != nil {
			return nil, err
		}
		if at+count > letters {
			return nil, formatError("a spot is outside the text")
		}
		after, err := r.uint(spotHashBytes)
		if err != nil {
			return nil, err
		}
		before, err := r.uint(spotHashBytes)
		if err != nil {
			return nil, err
		}
		flags, err := r.uint(1)
		if err != nil {
			return nil, err
		}
		spot := Spot{At: at, Letters: count, After: uint32(after), Before: uint32(before), Flags: byte(flags)}
		// BookOrbit ignores these where there are not enough letters, so they are written as 0.
		if at+spotLetters > letters {
			spot.After = 0
		}
		if at < spotLetters {
			spot.Before = 0
		}
		spots = append(spots, spot)
	}
	return spots, nil
}

func unpackSketch(packed []byte) ([]uint64, error) {
	r := packReader{data: packed}
	var sketch []uint64
	for r.more() {
		if len(sketch) == SketchSize {
			return nil, formatError("the sketch is too long")
		}
		hash, err := r.uint(hashBytes)
		if err != nil {
			return nil, err
		}
		if len(sketch) > 0 && hash <= sketch[len(sketch)-1] {
			return nil, formatError("the sketch is out of order")
		}
		sketch = append(sketch, hash)
	}
	return sketch, nil
}

type packWriter struct{ data []byte }

func (w *packWriter) varint(value int64) {
	w.data = binary.AppendUvarint(w.data, uint64(value))
}

func (w *packWriter) uint(value uint64, size int) {
	for shift := (size - 1) * 8; shift >= 0; shift -= 8 {
		w.data = append(w.data, byte(value>>shift))
	}
}

func packLandmarks(marks []Landmark) []byte {
	w := packWriter{data: make([]byte, 0, len(marks)*8)}
	var previous int64
	for _, mark := range marks {
		w.varint(mark.At - previous)
		w.uint(mark.Hash, hashBytes)
		previous = mark.At
	}
	return w.data
}

func packSpots(spots []Spot) []byte {
	w := packWriter{data: make([]byte, 0, len(spots)*10)}
	var previous int64
	for _, spot := range spots {
		w.varint(spot.At - previous)
		w.varint(spot.Letters)
		w.uint(uint64(spot.After), spotHashBytes)
		w.uint(uint64(spot.Before), spotHashBytes)
		w.uint(uint64(spot.Flags), 1)
		previous = spot.At
	}
	return w.data
}

func packSketch(sketch []uint64) []byte {
	w := packWriter{data: make([]byte, 0, len(sketch)*hashBytes)}
	for _, hash := range sketch {
		w.uint(hash, hashBytes)
	}
	return w.data
}
