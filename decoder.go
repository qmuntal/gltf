package gltf

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Open will open a glTF or GLB file specified by name and return the Document.
func Open(name string) (*Document, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	dec := NewDecoderFS(f, os.DirFS(filepath.Dir(name)))
	doc := new(Document)
	if err = dec.Decode(doc); err != nil {
		doc = nil
	}
	return doc, err
}

// A Decoder reads and decodes glTF and GLB values from an input stream.
//
// Only buffers with relative URIs will be read from Fsys.
// Fsys is called to read external resources.
type Decoder struct {
	Fsys fs.FS
	r    *bufio.Reader
}

// NewDecoder returns a new decoder that reads from r.
func NewDecoder(r io.Reader) *Decoder {
	return &Decoder{
		r: bufio.NewReader(r),
	}
}

// NewDecoder returns a new decoder that reads from r.
func NewDecoderFS(r io.Reader, fsys fs.FS) *Decoder {
	return &Decoder{
		Fsys: fsys,
		r:    bufio.NewReader(r),
	}
}

// Decode reads the next JSON-encoded value from its
// input and stores it in the value pointed to by doc.
func (d *Decoder) Decode(doc *Document) error {
	isBinary, err := d.decodeDocument(doc)
	if err != nil {
		return err
	}

	var externalBufferIndex = 0
	if isBinary && len(doc.Buffers) > 0 && doc.Buffers[0].URI == "" {
		externalBufferIndex = 1
		if err := d.decodeBinaryBuffer(doc.Buffers[0]); err != nil {
			return err
		}
	}
	for i := externalBufferIndex; i < len(doc.Buffers); i++ {
		if !isBinary && doc.Buffers[i].URI == "" {
			// A JSON buffer without a URI has no resource to load.
			if err := d.validateBuffer(doc.Buffers[i]); err != nil {
				return err
			}
			continue
		}
		if err := d.decodeBuffer(doc.Buffers[i]); err != nil {
			return err
		}
	}
	return nil
}

// normalizeIntegers rewrites integral decimal and exponent numbers in already
// validated JSON. encoding/json only accepts integer syntax for integer fields.
func normalizeIntegers(data []byte) []byte {
	var out []byte
	last := 0
	for i := 0; i < len(data); i++ {
		if data[i] == '"' {
			for i++; data[i] != '"'; i++ {
				if data[i] == '\\' {
					i++
				}
			}
			continue
		}
		if data[i] < '0' || data[i] > '9' {
			continue
		}
		start := i
		for i+1 < len(data) && strings.ContainsRune("0123456789.eE+-", rune(data[i+1])) {
			i++
		}
		num := data[start : i+1]
		if bytes.IndexAny(num, ".eE") < 0 {
			continue
		}
		if integer, ok := decimalInteger(string(num)); ok {
			out = append(out, data[last:start]...)
			out = append(out, integer...)
			last = i + 1
		}
	}
	if last == 0 {
		return data
	}
	return append(out, data[last:]...)
}

// Work in decimal to avoid rounding a fractional value to an integer.
func decimalInteger(num string) (string, bool) {
	mantissa, exponent, _ := strings.Cut(num, "e")
	if exponent == "" {
		mantissa, exponent, _ = strings.Cut(num, "E")
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return "0", true
	}
	var exp int64
	if exponent != "" {
		var err error
		exp, err = strconv.ParseInt(exponent, 10, 32)
		if err != nil {
			return "", false
		}
	}
	significant := strings.TrimRight(digits, "0")
	zeros := exp - int64(len(fraction)) + int64(len(digits)-len(significant))
	// Bound expansion to the width of a uint64; json checks the target range.
	if zeros < 0 || int64(len(significant))+zeros > 20 {
		return "", false
	}
	return significant + strings.Repeat("0", int(zeros)), true
}

func (d *Decoder) decodeDocument(doc *Document) (bool, error) {
	glbHeader, err := d.readGLBHeader()
	if err != nil {
		return false, err
	}
	var (
		jd       *json.Decoder
		isBinary bool
	)
	var jsonChunk *io.LimitedReader
	if glbHeader != nil {
		jsonChunk = &io.LimitedReader{R: d.r, N: int64(glbHeader.JSONHeader.Length)}
		jd = json.NewDecoder(jsonChunk)
		isBinary = true
	} else {
		jd = json.NewDecoder(d.r)
		isBinary = false
	}

	err = jd.Decode(doc)
	if err == nil && jsonChunk != nil {
		// json.Decoder stops at the closing brace, so skip whatever is left of
		// the chunk (its padding) before the BIN chunk header is read.
		_, err = io.Copy(io.Discard, jsonChunk)
	}
	return isBinary, err
}

func (d *Decoder) readGLBHeader() (*glbHeader, error) {
	var header glbHeader
	chunk, err := d.r.Peek(binary.Size(header))
	if err != nil {
		return nil, nil
	}
	r := bytes.NewReader(chunk)
	binary.Read(r, binary.LittleEndian, &header)
	if header.Magic != glbHeaderMagic {
		return nil, nil
	}
	d.r.Read(chunk)
	return &header, d.validateGLBHeader(&header)
}

func (d *Decoder) validateGLBHeader(header *glbHeader) error {
	if header.Version != 2 || header.JSONHeader.Type != glbChunkJSON || uint64(header.JSONHeader.Length)+uint64(binary.Size(header)) > uint64(header.Length) {
		return errors.New("gltf: Invalid GLB JSON header")
	}
	return nil
}

func (d *Decoder) chunkHeader() (*chunkHeader, error) {
	var header chunkHeader
	if err := binary.Read(d.r, binary.LittleEndian, &header); err != nil {
		return nil, err
	}
	return &header, nil
}

func (d *Decoder) decodeBuffer(buffer *Buffer) error {
	if err := d.validateBuffer(buffer); err != nil {
		return err
	}
	if buffer.URI == "" {
		return errors.New("gltf: buffer without URI")
	}
	var err error
	if buffer.IsEmbeddedResource() {
		buffer.Data, err = buffer.marshalData()
	} else {
		uri := buffer.URI
		if sanitized, ok := sanitizeURI(uri); ok {
			uri = sanitized
		}
		err = validateBufferURI(uri)
		if err == nil && d.Fsys != nil {
			buffer.Data, err = fs.ReadFile(d.Fsys, uri)
			if len(buffer.Data) > int(buffer.ByteLength) {
				buffer.Data = buffer.Data[:buffer.ByteLength:buffer.ByteLength]
			}
		}
	}
	if err != nil {
		buffer.Data = nil
	}
	return err
}

func (d *Decoder) decodeBinaryBuffer(buffer *Buffer) error {
	if err := d.validateBuffer(buffer); err != nil {
		return err
	}
	header, err := d.chunkHeader()
	if err != nil {
		return err
	}
	// A GLB BIN chunk length is a uint32, so buffer.ByteLength must fit in one.
	// Reject anything outside that range up front: it can never match a valid
	// header, and doing so before the conversions below prevents an oversized
	// byteLength from being truncated into a value that spuriously passes the
	// header.Length bounds check.
	if buffer.ByteLength < 0 || int64(buffer.ByteLength) > math.MaxUint32 {
		return errors.New("gltf: Invalid GLB BIN header")
	}
	if header.Type != glbChunkBIN || header.Length < uint32(buffer.ByteLength) || header.Length > uint32(buffer.ByteLength+3) {
		return errors.New("gltf: Invalid GLB BIN header")
	}
	// buffer.ByteLength comes from the untrusted JSON header, so read the binary
	// chunk by growing the buffer as the data arrives rather than allocating
	// buffer.ByteLength up front, which a corrupt length could otherwise use to
	// force a huge allocation before any data is read.
	buffer.Data, err = io.ReadAll(io.LimitReader(d.r, int64(buffer.ByteLength)))
	if err != nil {
		return err
	}
	if len(buffer.Data) != buffer.ByteLength {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func (d *Decoder) validateBuffer(buffer *Buffer) error {
	if buffer.ByteLength <= 0 {
		return fmt.Errorf("gltf: Invalid buffer.byteLength value = %d", buffer.ByteLength)
	}
	return nil
}

func validateBufferURI(uri string) error {
	if u, err := url.Parse(uri); err == nil && u.Scheme != "" {
		return nil
	}
	if !filepath.IsLocal(uri) {
		return fmt.Errorf("gltf: Invalid buffer.uri value '%s'", uri)
	}
	return nil
}

func sanitizeURI(uri string) (string, bool) {
	uri = strings.Replace(uri, "\\", "/", -1)
	uri = strings.Replace(uri, "/./", "/", -1)
	uri = strings.TrimPrefix(uri, "./")
	u, err := url.Parse(uri)
	if err != nil {
		return "", false
	}
	if u.Scheme == "" {
		// URI should always be decoded before using it in a file path.
		uri, err = url.PathUnescape(uri)
		if err != nil {
			return "", false
		}
	} else {
		uri = u.String()
	}
	return uri, true
}
