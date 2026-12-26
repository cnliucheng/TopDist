package ipa

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
)

var pngSignature = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}

const maxDecodedPNGBytes = maxIconBytes * 4

// normalizePNG validates a standard PNG or converts an Apple CgBI-optimized PNG
// (raw deflate IDAT, BGRA premultiplied pixels) into a standard PNG.
func normalizePNG(data []byte) ([]byte, error) {
	if _, err := png.Decode(bytes.NewReader(data)); err == nil {
		return data, nil
	}
	return decodeCgBIPNG(data)
}

func decodeCgBIPNG(data []byte) ([]byte, error) {
	if len(data) < len(pngSignature) || !bytes.Equal(data[:len(pngSignature)], pngSignature) {
		return nil, errors.New("not a valid PNG signature")
	}

	pos := len(pngSignature)
	firstChunk := true
	hasCgBI := false
	hasIHDR := false
	var width, height int
	var bitDepth, colorType, interlace byte
	var idat bytes.Buffer

	for pos+8 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		chunkType := string(data[pos+4 : pos+8])
		pos += 8
		if length < 0 || pos+length+4 > len(data) {
			return nil, errors.New("truncated PNG chunk")
		}
		payload := data[pos : pos+length]
		pos += length + 4 // skip CRC

		if firstChunk {
			firstChunk = false
			if chunkType == "CgBI" {
				hasCgBI = true
				continue
			}
		}

		switch chunkType {
		case "IHDR":
			if len(payload) < 13 {
				return nil, errors.New("invalid IHDR chunk")
			}
			width = int(binary.BigEndian.Uint32(payload[0:4]))
			height = int(binary.BigEndian.Uint32(payload[4:8]))
			bitDepth = payload[8]
			colorType = payload[9]
			interlace = payload[12]
			if width <= 0 || height <= 0 {
				return nil, errors.New("invalid PNG dimensions")
			}
			hasIHDR = true
		case "IDAT":
			idat.Write(payload)
		case "IEND":
			pos = len(data)
		}
	}

	if !hasCgBI {
		return nil, errors.New("invalid PNG image")
	}
	if !hasIHDR || idat.Len() == 0 {
		return nil, errors.New("incomplete CgBI PNG")
	}
	if bitDepth != 8 || (colorType != 2 && colorType != 6) || interlace != 0 {
		return nil, fmt.Errorf("unsupported CgBI PNG format: depth=%d color=%d interlace=%d", bitDepth, colorType, interlace)
	}

	bpp := 3
	if colorType == 6 {
		bpp = 4
	}
	stride := int64(width) * int64(bpp)
	expectedSize := int64(height) * (1 + stride)
	if expectedSize <= 0 || expectedSize > maxDecodedPNGBytes {
		return nil, errors.New("CgBI PNG exceeds size limit")
	}

	fr := flate.NewReader(&idat)
	defer fr.Close()
	raw, err := io.ReadAll(io.LimitReader(fr, expectedSize+1))
	if err != nil {
		return nil, fmt.Errorf("decompress CgBI IDAT: %w", err)
	}
	if int64(len(raw)) != expectedSize {
		return nil, fmt.Errorf("unexpected CgBI scanline length: got %d want %d", len(raw), expectedSize)
	}

	rowLen := int(stride)
	unfiltered := make([]byte, height*rowLen)
	for y := 0; y < height; y++ {
		filter := raw[y*(1+rowLen)]
		src := raw[y*(1+rowLen)+1 : (y+1)*(1+rowLen)]
		dst := unfiltered[y*rowLen : (y+1)*rowLen]
		var prev []byte
		if y > 0 {
			prev = unfiltered[(y-1)*rowLen : y*rowLen]
		}
		if err := unfilterRow(filter, src, dst, prev, bpp); err != nil {
			return nil, err
		}
	}

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		row := unfiltered[y*rowLen : (y+1)*rowLen]
		for x := 0; x < width; x++ {
			off := x * bpp
			b := row[off]
			g := row[off+1]
			r := row[off+2]
			a := byte(255)
			if colorType == 6 {
				a = row[off+3]
				if a > 0 {
					r = unpremultiply(r, a)
					g = unpremultiply(g, a)
					b = unpremultiply(b, a)
				} else {
					r, g, b = 0, 0, 0
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: a})
		}
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("encode normalized PNG: %w", err)
	}
	return out.Bytes(), nil
}

func unpremultiply(c, a byte) byte {
	v := (int(c)*255 + int(a)/2) / int(a)
	if v > 255 {
		return 255
	}
	return byte(v)
}

func unfilterRow(filter byte, src, dst, prev []byte, bpp int) error {
	switch filter {
	case 0: // None
		copy(dst, src)
	case 1: // Sub
		for i := range src {
			var left byte
			if i >= bpp {
				left = dst[i-bpp]
			}
			dst[i] = src[i] + left
		}
	case 2: // Up
		for i := range src {
			var up byte
			if prev != nil {
				up = prev[i]
			}
			dst[i] = src[i] + up
		}
	case 3: // Average
		for i := range src {
			var left, up int
			if i >= bpp {
				left = int(dst[i-bpp])
			}
			if prev != nil {
				up = int(prev[i])
			}
			dst[i] = src[i] + byte((left+up)/2)
		}
	case 4: // Paeth
		for i := range src {
			var left, up, upLeft byte
			if i >= bpp {
				left = dst[i-bpp]
			}
			if prev != nil {
				up = prev[i]
				if i >= bpp {
					upLeft = prev[i-bpp]
				}
			}
			dst[i] = src[i] + paethPredictor(left, up, upLeft)
		}
	default:
		return fmt.Errorf("unsupported PNG filter type: %d", filter)
	}
	return nil
}

func paethPredictor(a, b, c byte) byte {
	ia, ib, ic := int(a), int(b), int(c)
	p := ia + ib - ic
	pa := absInt(p - ia)
	pb := absInt(p - ib)
	pc := absInt(p - ic)
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
