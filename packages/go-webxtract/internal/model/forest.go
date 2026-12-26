// Package model 负责解码并推理从上游 Webxtract JS 发行包提取的 v10.4 量化 GBDT 森林集成模型。
package model

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

//go:embed weights/v10_4.bin
var embeddedWeights []byte

const (
	leafTagThreshold = 160
	leafFeatureMark  = 255
	leafEscapeCode   = 65535
	leafQuantOffset  = 53248.0
	leafQuantScale   = 4096.0
	headCount        = 10
)

// ErrInvalidWeights 表示二进制模型权重数据损坏或格式非法。
var ErrInvalidWeights = errors.New("model: invalid v10.4 weights binary")

// Forest 保存扁平化先序存储的量化梯度提升决策树森林。
type Forest struct {
	base    float64
	roots   []uint32
	feature []uint8
	right   []uint32
	values  []float64
}

// Predict 根据匹配编译槽位顺序的特征向量计算 sigmoid 概率。
// 缺失的尾部槽位按 0 处理。
func (f *Forest) Predict(x []float64) float64 {
	sum := f.base
	for _, root := range f.roots {
		idx := root
		for f.feature[idx] != leafFeatureMark {
			featIdx := int(f.feature[idx])
			var val float64
			if featIdx < len(x) {
				val = x[featIdx]
			}
			if val <= f.values[idx] {
				idx++
			} else {
				idx = f.right[idx]
			}
		}
		sum += f.values[idx]
	}
	return 1.0 / (1.0 + math.Exp(-sum))
}

// Ensemble 包含 Webxtract v10.4 的全部十个分类头。
type Ensemble struct {
	Page      *Forest
	Title     *Forest
	Author    *Forest
	Date      *Forest
	Root      *Forest
	Semantic  *Forest
	Structure *Forest
	Complete  *Forest
	Passage   *Forest
	Intent    *Forest
}

// Body 对 semantic 与 structure 两个块分类器取平均值，与 JS 端保持一致。
func (e *Ensemble) Body(x []float64) float64 {
	return (e.Semantic.Predict(x) + e.Structure.Predict(x)) / 2.0
}

// LoadDefault 解析内嵌的 v10.4 模型权重二进制文件。
func LoadDefault() (*Ensemble, error) {
	return Parse(embeddedWeights)
}

// Parse 将未压缩的 v10.4 原始权重字节流解码为 Ensemble。
func Parse(data []byte) (*Ensemble, error) {
	r := &reader{buf: data}
	heads := make([]*Forest, 0, headCount)
	for h := 0; h < headCount; h++ {
		f, err := r.readForest()
		if err != nil {
			return nil, fmt.Errorf("head %d: %w", h, err)
		}
		heads = append(heads, f)
	}
	if r.off != len(r.buf) {
		return nil, fmt.Errorf("%w: trailing bytes (%d of %d)", ErrInvalidWeights, r.off, len(r.buf))
	}
	return &Ensemble{
		Page:      heads[0],
		Title:     heads[1],
		Author:    heads[2],
		Date:      heads[3],
		Root:      heads[4],
		Semantic:  heads[5],
		Structure: heads[6],
		Complete:  heads[7],
		Passage:   heads[8],
		Intent:    heads[9],
	}, nil
}

type reader struct {
	buf []byte
	off int
}

func (r *reader) readByte() (byte, error) {
	if r.off >= len(r.buf) {
		return 0, fmt.Errorf("%w: unexpected EOF at %d", ErrInvalidWeights, r.off)
	}
	b := r.buf[r.off]
	r.off++
	return b, nil
}

func (r *reader) readUint16LE() (uint16, error) {
	if r.off+2 > len(r.buf) {
		return 0, fmt.Errorf("%w: unexpected EOF reading uint16 at %d", ErrInvalidWeights, r.off)
	}
	v := binary.LittleEndian.Uint16(r.buf[r.off : r.off+2])
	r.off += 2
	return v, nil
}

func (r *reader) readFloat32LE() (float32, error) {
	if r.off+4 > len(r.buf) {
		return 0, fmt.Errorf("%w: unexpected EOF reading float32 LE at %d", ErrInvalidWeights, r.off)
	}
	bits := binary.LittleEndian.Uint32(r.buf[r.off : r.off+4])
	r.off += 4
	return math.Float32frombits(bits), nil
}

// readFloat32BE 与 JS DataView.getFloat32(offset) 默认大端序读取保持一致。
func (r *reader) readFloat32BE() (float32, error) {
	if r.off+4 > len(r.buf) {
		return 0, fmt.Errorf("%w: unexpected EOF reading float32 BE at %d", ErrInvalidWeights, r.off)
	}
	bits := binary.BigEndian.Uint32(r.buf[r.off : r.off+4])
	r.off += 4
	return math.Float32frombits(bits), nil
}

func (r *reader) readForest() (*Forest, error) {
	base, err := r.readFloat32LE()
	if err != nil {
		return nil, err
	}
	countByte, err := r.readByte()
	if err != nil {
		return nil, err
	}
	count := int(countByte)

	f := &Forest{
		base:  float64(base),
		roots: make([]uint32, 0, count),
	}
	for t := 0; t < count; t++ {
		f.roots = append(f.roots, uint32(len(f.feature)))
		if err := r.unpackNode(f); err != nil {
			return nil, fmt.Errorf("tree %d: %w", t, err)
		}
	}
	return f, nil
}

func (r *reader) unpackNode(f *Forest) error {
	idx := len(f.feature)
	feat, err := r.readByte()
	if err != nil {
		return err
	}
	f.feature = append(f.feature, feat)
	f.right = append(f.right, 0)

	if feat >= leafTagThreshold {
		f.feature[idx] = leafFeatureMark
		low, err := r.readByte()
		if err != nil {
			return err
		}
		code := int(feat)*256 + int(low)
		if code == leafEscapeCode {
			val, err := r.readFloat32BE()
			if err != nil {
				return err
			}
			f.values = append(f.values, float64(val))
		} else {
			f.values = append(f.values, (float64(code)-leafQuantOffset)/leafQuantScale)
		}
		return nil
	}

	// 内部节点的分裂阈值以小端序存储 IEEE-754 float32 的高 16 位（类 bfloat16 截断）。
	hi, err := r.readUint16LE()
	if err != nil {
		return err
	}
	thresh := math.Float32frombits(uint32(hi) << 16)
	f.values = append(f.values, float64(thresh))

	if err := r.unpackNode(f); err != nil {
		return err
	}
	f.right[idx] = uint32(len(f.feature))
	return r.unpackNode(f)
}
