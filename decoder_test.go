package gltf

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-test/deep"
)

func readFile(path string) []byte {
	r, _ := os.ReadFile(path)
	return r
}

func TestDecodeIntegralNumbers(t *testing.T) {
	const input = `{"asset":{"version":"2.0"},"buffers":[{"byteLength":1}],
		"bufferViews":[{"buffer":0.0,"byteLength":1e0}],
		"meshes":[{"primitives":[{"attributes":{"POSITION":10e-1},"mode":4.0}]}],
		"nodes":[{"name":"1e0","children":[1.2E+1],"translation":[0.5,0,0]}]}`
	var doc Document
	if err := NewDecoderFS(strings.NewReader(input), fstest.MapFS{}).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	p, n := doc.Meshes[0].Primitives[0], doc.Nodes[0]
	if doc.BufferViews[0].ByteLength != 1 || p.Attributes[POSITION] != 1 || p.Mode != PrimitiveTriangles ||
		n.Name != "1e0" || n.Children[0] != 12 || n.Translation[0] != 0.5 {
		t.Fatalf("unexpected values: %+v %+v %+v", doc.BufferViews[0], p, n)
	}
	for _, number := range []string{"1.00000000000000001", "1e-1", "1e100000000", "9223372036854775808.0", `"1e0"`} {
		input := `{"asset":{"version":"2.0"},"scene":` + number + `}`
		if err := NewDecoder(strings.NewReader(input)).Decode(&doc); err == nil {
			t.Errorf("accepted scene index %s", number)
		}
	}
}

func TestDecodeDataURL(t *testing.T) {
	const input = `{"asset":{"version":"2.0"},"buffers":[{"byteLength":1,"uri":"data:application/gltf-buffer,0"}]}`
	chunk := input + strings.Repeat(" ", -len(input)&3)
	var glb bytes.Buffer
	binary.Write(&glb, binary.LittleEndian, []uint32{glbHeaderMagic, 2, uint32(20 + len(chunk)), uint32(len(chunk)), glbChunkJSON})
	glb.WriteString(chunk)
	for _, r := range []io.Reader{strings.NewReader(input), &glb} {
		var doc Document
		if err := NewDecoderFS(r, fstest.MapFS{}).Decode(&doc); err != nil {
			t.Fatal(err)
		}
		if b := doc.Buffers[0]; !b.IsEmbeddedResource() || string(b.Data) != "0" {
			t.Errorf("unexpected buffer: %+v", b)
		}
	}
}

func TestOpen(t *testing.T) {
	deep.FloatPrecision = 5
	type args struct {
		name     string
		embedded string
	}
	tests := []struct {
		args    args
		want    *Document
		wantErr bool
	}{
		{args{"openError", ""}, nil, true},
		{args{"testdata/Cube/glTF/Cube.gltf", ""}, &Document{
			Accessors: []*Accessor{
				{BufferView: Index(0), ByteOffset: 0, ComponentType: ComponentUshort, Count: 36, Max: []float64{35}, Min: []float64{0}, Type: AccessorScalar},
				{BufferView: Index(1), ByteOffset: 0, ComponentType: ComponentFloat, Count: 36, Max: []float64{1, 1, 1}, Min: []float64{-1, -1, -1}, Type: AccessorVec3},
				{BufferView: Index(2), ByteOffset: 0, ComponentType: ComponentFloat, Count: 36, Max: []float64{1, 1, 1}, Min: []float64{-1, -1, -1}, Type: AccessorVec3},
				{BufferView: Index(3), ByteOffset: 0, ComponentType: ComponentFloat, Count: 36, Max: []float64{1, 0, 0, 1}, Min: []float64{0, 0, -1, -1}, Type: AccessorVec4},
				{BufferView: Index(4), ByteOffset: 0, ComponentType: ComponentFloat, Count: 36, Max: []float64{1, 1}, Min: []float64{-1, -1}, Type: AccessorVec2}},
			Asset: Asset{Generator: "VKTS glTF 2.0 exporter", Version: "2.0"},
			BufferViews: []*BufferView{
				{Buffer: 0, ByteLength: 72, ByteOffset: 0, Target: TargetElementArrayBuffer},
				{Buffer: 0, ByteLength: 432, ByteOffset: 72, Target: TargetArrayBuffer},
				{Buffer: 0, ByteLength: 432, ByteOffset: 504, Target: TargetArrayBuffer},
				{Buffer: 0, ByteLength: 576, ByteOffset: 936, Target: TargetArrayBuffer},
				{Buffer: 0, ByteLength: 288, ByteOffset: 1512, Target: TargetArrayBuffer},
			},
			Buffers:   []*Buffer{{ByteLength: 1800, URI: "Cube.bin", Data: readFile("testdata/Cube/glTF/Cube.bin")}},
			Images:    []*Image{{URI: "Cube_BaseColor.png"}, {URI: "Cube_MetallicRoughness.png"}},
			Materials: []*Material{{Name: "Cube", AlphaMode: AlphaOpaque, AlphaCutoff: Float(0.5), PBRMetallicRoughness: &PBRMetallicRoughness{BaseColorFactor: &[4]float64{1, 1, 1, 1}, MetallicFactor: Float(1), RoughnessFactor: Float(1), BaseColorTexture: &TextureInfo{Index: 0}, MetallicRoughnessTexture: &TextureInfo{Index: 1}}}},
			Meshes:    []*Mesh{{Name: "Cube", Primitives: []*Primitive{{Indices: Index(0), Material: Index(0), Mode: PrimitiveTriangles, Attributes: PrimitiveAttributes{NORMAL: 2, POSITION: 1, TANGENT: 3, TEXCOORD_0: 4}}}}},
			Nodes:     []*Node{{Mesh: Index(0), Name: "Cube", Matrix: [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}}},
			Samplers:  []*Sampler{{WrapS: WrapRepeat, WrapT: WrapRepeat}},
			Scene:     Index(0),
			Scenes:    []*Scene{{Nodes: []int{0}}},
			Textures: []*Texture{
				{Sampler: Index(0), Source: Index(0)}, {Sampler: Index(0), Source: Index(1)},
			},
		}, false},
		{args{"testdata/Cameras/glTF/Cameras.gltf", "testdata/Cameras/glTF-Embedded/Cameras.gltf"}, &Document{
			Accessors: []*Accessor{
				{BufferView: Index(0), ByteOffset: 0, ComponentType: ComponentUshort, Count: 6, Max: []float64{3}, Min: []float64{0}, Type: AccessorScalar},
				{BufferView: Index(1), ByteOffset: 0, ComponentType: ComponentFloat, Count: 4, Max: []float64{1, 1, 0}, Min: []float64{0, 0, 0}, Type: AccessorVec3},
			},
			Asset: Asset{Version: "2.0"},
			BufferViews: []*BufferView{
				{Buffer: 0, ByteLength: 12, ByteOffset: 0, Target: TargetElementArrayBuffer},
				{Buffer: 0, ByteLength: 48, ByteOffset: 12, Target: TargetArrayBuffer},
			},
			Buffers: []*Buffer{{ByteLength: 60, URI: "simpleSquare.bin", Data: readFile("testdata/Cameras/glTF/simpleSquare.bin")}},
			Cameras: []*Camera{
				{Type: "perspective", Perspective: &Perspective{AspectRatio: Float(1.0), Yfov: 0.7, Zfar: Float(100), Znear: 0.01}},
				{Type: "orthographic", Orthographic: &Orthographic{Xmag: 1.0, Ymag: 1.0, Zfar: 100, Znear: 0.01}},
			},
			Meshes: []*Mesh{{Primitives: []*Primitive{{Indices: Index(0), Mode: PrimitiveTriangles, Attributes: PrimitiveAttributes{POSITION: 1}}}}},
			Nodes: []*Node{
				{Mesh: Index(0), Matrix: [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}, Rotation: [4]float64{-0.3, 0, 0, 0.9}, Scale: [3]float64{1, 1, 1}},
				{Camera: Index(0), Matrix: [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}, Translation: [3]float64{0.5, 0.5, 3.0}},
				{Camera: Index(1), Matrix: [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}, Translation: [3]float64{0.5, 0.5, 3.0}},
			},
			Scene:  nil,
			Scenes: []*Scene{{Nodes: []int{0, 1, 2}}},
		}, false},
		{args{"testdata/BoxVertexColors/glTF-Binary/BoxVertexColors.glb", ""}, &Document{
			Accessors: []*Accessor{
				{BufferView: Index(0), ByteOffset: 0, ComponentType: ComponentUshort, Count: 36, Type: AccessorScalar},
				{BufferView: Index(1), ByteOffset: 0, ComponentType: ComponentFloat, Count: 24, Max: []float64{0.5, 0.5, 0.5}, Min: []float64{-0.5, -0.5, -0.5}, Type: AccessorVec3},
				{BufferView: Index(2), ByteOffset: 0, ComponentType: ComponentFloat, Count: 24, Type: AccessorVec3},
				{BufferView: Index(3), ByteOffset: 0, ComponentType: ComponentFloat, Count: 24, Type: AccessorVec4},
				{BufferView: Index(4), ByteOffset: 0, ComponentType: ComponentFloat, Count: 24, Type: AccessorVec2},
			},
			Asset: Asset{Version: "2.0", Generator: "FBX2glTF"},
			BufferViews: []*BufferView{
				{Buffer: 0, ByteLength: 72, ByteOffset: 0, Target: TargetElementArrayBuffer},
				{Buffer: 0, ByteLength: 288, ByteOffset: 72, Target: TargetArrayBuffer},
				{Buffer: 0, ByteLength: 288, ByteOffset: 360, Target: TargetArrayBuffer},
				{Buffer: 0, ByteLength: 384, ByteOffset: 648, Target: TargetArrayBuffer},
				{Buffer: 0, ByteLength: 192, ByteOffset: 1032, Target: TargetArrayBuffer},
			},
			Buffers:   []*Buffer{{ByteLength: 1224, Data: readFile("testdata/BoxVertexColors/glTF-Binary/BoxVertexColors.glb")[1628+20+8:]}},
			Materials: []*Material{{Name: "Default", AlphaMode: AlphaOpaque, AlphaCutoff: Float(0.5), PBRMetallicRoughness: &PBRMetallicRoughness{BaseColorFactor: &[4]float64{0.8, 0.8, 0.8, 1}, MetallicFactor: Float(0.1), RoughnessFactor: Float(0.99)}}},
			Meshes:    []*Mesh{{Name: "Cube", Primitives: []*Primitive{{Indices: Index(0), Material: Index(0), Mode: PrimitiveTriangles, Attributes: PrimitiveAttributes{POSITION: 1, COLOR_0: 3, NORMAL: 2, TEXCOORD_0: 4}}}}},
			Nodes: []*Node{
				{Name: "RootNode", Children: []int{1, 2, 3}, Matrix: [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}},
				{Name: "Mesh", Matrix: [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}},
				{Name: "Cube", Mesh: Index(0), Matrix: [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}},
				{Name: "Texture Group", Matrix: [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}},
			},
			Samplers: []*Sampler{{WrapS: WrapRepeat, WrapT: WrapRepeat}},
			Scene:    Index(0),
			Scenes:   []*Scene{{Name: "Root Scene", Nodes: []int{0}}},
		}, false},
		{args{"testdata/Box With Spaces/glTF/Box With Spaces.gltf", ""}, &Document{
			Accessors: []*Accessor{
				{BufferView: Index(0), ComponentType: ComponentFloat, Count: 24, Max: []float64{1, 1, 1}, Min: []float64{-1, -1, -1}, Type: AccessorVec3},
				{BufferView: Index(1), ComponentType: ComponentFloat, Count: 24, Type: AccessorVec3},
				{BufferView: Index(2), ComponentType: ComponentFloat, Count: 24, Type: AccessorVec2},
				{BufferView: Index(3), ComponentType: ComponentUshort, Count: 36, Type: AccessorScalar},
			},
			Asset: Asset{Generator: "Khronos glTF Blender I/O v1.3.48", Version: "2.0", Copyright: "CC0 by Ed Mackey, AGI"},
			BufferViews: []*BufferView{
				{ByteLength: 288, ByteOffset: 0},
				{ByteLength: 288, ByteOffset: 288},
				{ByteLength: 192, ByteOffset: 576},
				{ByteLength: 72, ByteOffset: 768},
			},
			Buffers: []*Buffer{{ByteLength: 840, URI: "Box With Spaces.bin", Data: readFile("testdata/Box With Spaces/glTF/Box With Spaces.bin")}},
			Images: []*Image{
				{Name: "Normal Map", MimeType: "image/png", URI: "Normal%20Map.png"},
				{Name: "glTF Logo With Spaces", MimeType: "image/png", URI: "glTF%20Logo%20With%20Spaces.png"},
				{Name: "Roughness Metallic", MimeType: "image/png", URI: "Roughness%20Metallic.png"},
			},
			Materials: []*Material{{
				Name: "Material", AlphaMode: AlphaOpaque, AlphaCutoff: Float(0.5), NormalTexture: &NormalTexture{Index: Index(0), Scale: Float(1)}, PBRMetallicRoughness: &PBRMetallicRoughness{
					BaseColorFactor: &[4]float64{1, 1, 1, 1}, MetallicFactor: Float(1), RoughnessFactor: Float(1), BaseColorTexture: &TextureInfo{Index: 1}, MetallicRoughnessTexture: &TextureInfo{Index: 2},
				}}},
			Meshes:   []*Mesh{{Name: "Cube", Primitives: []*Primitive{{Indices: Index(3), Material: Index(0), Mode: PrimitiveTriangles, Attributes: PrimitiveAttributes{NORMAL: 1, POSITION: 0, TEXCOORD_0: 2}}}}},
			Nodes:    []*Node{{Mesh: Index(0), Name: "Cube", Matrix: [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}}},
			Scene:    Index(0),
			Scenes:   []*Scene{{Name: "Scene", Nodes: []int{0}}},
			Textures: []*Texture{{Source: Index(0)}, {Source: Index(1)}, {Source: Index(2)}},
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.args.name, func(t *testing.T) {
			got, err := Open(tt.args.name)
			if (err != nil) != tt.wantErr {
				t.Errorf("Open() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if diff := deep.Equal(got, tt.want); diff != nil {
				t.Errorf("Open() = %v", diff)
				return
			}
			if tt.args.embedded != "" {
				got, err = Open(tt.args.embedded)
				if (err != nil) != tt.wantErr {
					t.Errorf("Open() error = %v, wantErr %v", err, tt.wantErr)
					return
				}
				for i, b := range got.Buffers {
					if b.IsEmbeddedResource() {
						tt.want.Buffers[i].EmbeddedResource()
					}
				}
				if diff := deep.Equal(got, tt.want); diff != nil {
					t.Errorf("Open() = %v", diff)
					return
				}
			}
		})
	}
}

func TestDecoder_decodeBuffer(t *testing.T) {
	type args struct {
		buffer *Buffer
	}
	tests := []struct {
		name    string
		d       *Decoder
		args    args
		want    []byte
		wantErr bool
	}{
		{"byteLength_0", &Decoder{}, args{&Buffer{ByteLength: 0, URI: "a.bin"}}, nil, true},
		{"noURI", &Decoder{}, args{&Buffer{ByteLength: 1, URI: ""}}, nil, true},
		{"invalidURI", &Decoder{}, args{&Buffer{ByteLength: 1, URI: "../a.bin"}}, nil, true},
		{"noSchemeErr", NewDecoder(nil), args{&Buffer{ByteLength: 3, URI: "ftp://a.bin"}}, nil, false},
		{"base", NewDecoderFS(nil, fstest.MapFS{"a.bin": &fstest.MapFile{Data: []byte("abcdfg")}}), args{&Buffer{ByteLength: 6, URI: "a.bin"}}, []byte("abcdfg"), false},
		{"dotdot", NewDecoderFS(nil, fstest.MapFS{"a..b.bin": &fstest.MapFile{Data: []byte("abcdfg")}}), args{&Buffer{ByteLength: 6, URI: "a..b.bin"}}, []byte("abcdfg"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.d.decodeBuffer(tt.args.buffer); (err != nil) != tt.wantErr {
				t.Errorf("Decoder.decodeBuffer() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(tt.args.buffer.Data, tt.want) {
				t.Errorf("Decoder.decodeBuffer() buffer = %v, want %v", tt.args.buffer.Data, tt.want)
			}
		})
	}
}

func TestDecoder_decodeBinaryBuffer(t *testing.T) {
	type args struct {
		buffer *Buffer
	}
	tests := []struct {
		name    string
		d       *Decoder
		args    args
		want    []byte
		wantErr bool
	}{
		{"base", NewDecoder(bytes.NewBuffer([]byte{0x06, 0x00, 0x00, 0x00, 0x42, 0x49, 0x4e, 0x00, 1, 2, 3, 4, 5, 6})),
			args{&Buffer{ByteLength: 6}}, []byte{1, 2, 3, 4, 5, 6}, false},
		{"smallbuffer", NewDecoder(bytes.NewBuffer([]byte{0x6, 0x00, 0x00, 0x00, 0x42, 0x49, 0x4e, 0x00, 1, 2, 3, 4, 5, 6})),
			args{&Buffer{ByteLength: 5}}, []byte{1, 2, 3, 4, 5}, false},
		{"bigbuffer", NewDecoder(bytes.NewBuffer([]byte{0x6, 0x00, 0x00, 0x00, 0x42, 0x49, 0x4e, 0x00, 1, 2, 3, 4, 5, 6})),
			args{&Buffer{ByteLength: 7}}, nil, true},
		{"invalidBuffer", new(Decoder), args{&Buffer{ByteLength: 0}}, nil, true},
		{"readErr", NewDecoder(bytes.NewBufferString("")), args{&Buffer{ByteLength: 1}}, nil, true},
		{"invalidHeader", NewDecoder(bytes.NewBufferString("aaaaaaaa")), args{&Buffer{ByteLength: 1}}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.d.decodeBinaryBuffer(tt.args.buffer); (err != nil) != tt.wantErr {
				t.Errorf("Decoder.decodeBinaryBuffer() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(tt.args.buffer.Data, tt.want) {
				t.Errorf("Decoder.decodeBinaryBuffer() buffer = %v, want %v", tt.args.buffer.Data, tt.want)
			}
		})
	}
}

func TestDecoder_Decode(t *testing.T) {
	type args struct {
		doc *Document
	}
	tests := []struct {
		name    string
		d       *Decoder
		args    args
		wantErr bool
	}{
		{"baseJSON", NewDecoderFS(bytes.NewBufferString("{\"asset\":{\"version\":\"2.0\"},\"buffers\": [{\"byteLength\": 1, \"URI\": \"a.bin\"}]}"), fstest.MapFS{"a.bin": &fstest.MapFile{Data: []byte("abcdfg")}}), args{new(Document)}, false},
		{"onlyGLBHeader", NewDecoderFS(bytes.NewBuffer([]byte{0x67, 0x6c, 0x54, 0x46, 0x02, 0x00, 0x00, 0x00, 0x40, 0x0b, 0x00, 0x00, 0x5c, 0x06, 0x00, 0x00, 0x4a, 0x53, 0x4f, 0x4e}), fstest.MapFS{"a.bin": &fstest.MapFile{Data: []byte("abcdfg")}}), args{new(Document)}, true},
		{"glbJSONLengthOverflow", NewDecoder(io.MultiReader(bytes.NewReader([]byte{0x67, 0x6c, 0x54, 0x46, 0x02, 0x00, 0x00, 0x00, 0x14, 0x00, 0x00, 0x00, 0xfc, 0xff, 0xff, 0xff, 0x4a, 0x53, 0x4f, 0x4e}), strings.NewReader(`{"asset":{"version":"2.0"}}`))), args{new(Document)}, true},
		{"glbNoJSONChunk", NewDecoderFS(bytes.NewBuffer([]byte{0x67, 0x6c, 0x54, 0x46, 0x02, 0x00, 0x00, 0x00, 0x40, 0x0b, 0x00, 0x00, 0x5c, 0x06, 0x00, 0x00, 0x4a, 0x52, 0x4f, 0x4e}), fstest.MapFS{"a.bin": &fstest.MapFile{Data: []byte("abcdfg")}}), args{new(Document)}, true},
		{"empty", NewDecoder(bytes.NewBufferString("")), args{new(Document)}, true},
		{"invalidJSON", NewDecoder(bytes.NewBufferString("{asset: {}}")), args{new(Document)}, true},
		{"invalidBuffer", NewDecoder(bytes.NewBufferString("{\"buffers\": [{\"byteLength\": 0}]}")), args{new(Document)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.d.Decode(tt.args.doc); (err != nil) != tt.wantErr {
				t.Errorf("Decoder.Decode() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestSampler_Decode(t *testing.T) {

	tests := []struct {
		name    string
		s       []byte
		want    *Sampler
		wantErr bool
	}{
		{"empty", []byte(`{}`), &Sampler{}, false},
		{"nondefault",
			[]byte(`{"minFilter":9728,"wrapT":33071}`),
			&Sampler{MagFilter: MagUndefined, MinFilter: MinNearest, WrapS: WrapRepeat, WrapT: WrapClampToEdge},
			false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got Sampler
			err := json.Unmarshal(tt.s, &got)
			if (err != nil) != tt.wantErr {
				t.Errorf("Unmarshaling Sampler error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(&got, tt.want) {
				t.Errorf("Unmarshaling Sampler = %v, want %v", string(tt.s), tt.want)
			}
		})
	}
}

// TestDecodeBinaryBufferOversized ensures a GLB whose buffer byteLength is far
// larger than the data actually present does not trigger a huge allocation.
// Before the fix, decodeBinaryBuffer ran make([]byte, buffer.ByteLength) and
// attempted a multi-GiB allocation from this ~96 byte input.
func TestDecodeBinaryBufferOversized(t *testing.T) {
	const byteLength = 0xFFFFFFFC // ~4 GiB, small enough that byteLength+3 does not overflow uint32
	if byteLength > math.MaxInt {
		t.Skip("byteLength does not fit in int on this platform")
	}

	jsonChunk := []byte(`{"asset":{"version":"2.0"},"buffers":[{"byteLength":4294967292}]}`)
	for len(jsonChunk)%4 != 0 {
		jsonChunk = append(jsonChunk, ' ')
	}

	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, uint32(glbHeaderMagic))
	binary.Write(&b, binary.LittleEndian, uint32(2))              // version
	binary.Write(&b, binary.LittleEndian, uint32(0xFFFFFFF0))     // overall length
	binary.Write(&b, binary.LittleEndian, uint32(len(jsonChunk))) // JSON chunk length
	binary.Write(&b, binary.LittleEndian, uint32(glbChunkJSON))   // JSON chunk type
	b.Write(jsonChunk)
	binary.Write(&b, binary.LittleEndian, uint32(byteLength))  // BIN chunk length
	binary.Write(&b, binary.LittleEndian, uint32(glbChunkBIN)) // BIN chunk type
	// no BIN data follows

	err := NewDecoder(bytes.NewReader(b.Bytes())).Decode(new(Document))
	if err == nil {
		t.Fatal("expected error for truncated oversized binary buffer, got nil")
	}
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("expected io.ErrUnexpectedEOF; got %v", err)
	}
}

// TestDecodeGLBJSONChunkPadding ensures the BIN chunk header is read from where
// the BIN chunk starts, whatever padding follows the JSON object. json.Decoder
// stops at the closing brace, so when the brace ended one of its reads the
// padding was left unread and taken for the BIN chunk header. Exporters such
// as trimesh pad an already aligned JSON chunk with four spaces.
func TestDecodeGLBJSONChunkPadding(t *testing.T) {
	bin := []byte{1, 2, 3, 4}
	glb := func(braceEnd int) []byte {
		head := `{"asset":{"version":"2.0"},"buffers":[{"byteLength":4}],"nodes":[{"name":"`
		tail := `"}]}`
		jsonChunk := head + strings.Repeat("a", braceEnd-len(head)-len(tail)) + tail + "    "
		var b bytes.Buffer
		binary.Write(&b, binary.LittleEndian, uint32(glbHeaderMagic))
		binary.Write(&b, binary.LittleEndian, uint32(2)) // version
		binary.Write(&b, binary.LittleEndian, uint32(12+8+len(jsonChunk)+8+len(bin)))
		binary.Write(&b, binary.LittleEndian, uint32(len(jsonChunk)))
		binary.Write(&b, binary.LittleEndian, uint32(glbChunkJSON))
		b.WriteString(jsonChunk)
		binary.Write(&b, binary.LittleEndian, uint32(len(bin)))
		binary.Write(&b, binary.LittleEndian, uint32(glbChunkBIN))
		b.Write(bin)
		return b.Bytes()
	}
	// 1024, 4076 and 8192 end one of json.Decoder's reads; 1020 and 4072 do not.
	for _, braceEnd := range []int{1020, 1024, 4072, 4076, 8192} {
		t.Run(strconv.Itoa(braceEnd), func(t *testing.T) {
			doc := new(Document)
			if err := NewDecoder(bytes.NewReader(glb(braceEnd))).Decode(doc); err != nil {
				t.Fatalf("Decoder.Decode() error = %v", err)
			}
			if !bytes.Equal(doc.Buffers[0].Data, bin) {
				t.Errorf("Decoder.Decode() buffer = %v, want %v", doc.Buffers[0].Data, bin)
			}
		})
	}
}
