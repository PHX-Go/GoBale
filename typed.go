package gobale

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// ErrBadData is returned when callback data does not decode into the expected struct
var ErrBadData = errors.New("gobale: callback data does not match the expected format")

// TypedData encodes a struct into callback data ("buy:42:2") and decodes it back, so buttons carry typed values
//
//	type Buy struct{ ID int; Qty int }
//	buy := gobale.NewData[Buy]("buy")
//	c.Reply().Text("x").Buttons(buy.Btn("خرید", Buy{ID: 42, Qty: 2})).Go()
//	bot.On().Callback(buy.Pattern()).Do(buy.Handle(func(c *gobale.Ctx, v Buy) error { ... }))
type TypedData[T any] struct {
	prefix string
	fields []int
}

// NewData prepares typed callback data; T must be a struct of strings, integers, bools or floats.
// Misuse panics at startup.
func NewData[T any](prefix string) *TypedData[T] {
	if prefix == "" || strings.ContainsAny(prefix, ":*{} ") {
		panic(fmt.Sprintf("gobale: invalid typed data prefix %q", prefix))
	}
	var zero T
	t := reflect.TypeOf(zero)
	if t == nil || t.Kind() != reflect.Struct {
		panic("gobale: NewData needs a struct type")
	}
	d := &TypedData[T]{prefix: prefix}
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			panic(fmt.Sprintf("gobale: typed data field %s must be exported", f.Name))
		}
		switch f.Type.Kind() {
		case reflect.String, reflect.Bool, reflect.Float32, reflect.Float64,
			reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		default:
			panic(fmt.Sprintf("gobale: typed data field %s has unsupported type %s", f.Name, f.Type))
		}
		d.fields = append(d.fields, i)
	}
	return d
}

var escaper = strings.NewReplacer("%", "%25", ":", "%3A")
var unescaper = strings.NewReplacer("%3A", ":", "%25", "%")

// Encode renders the value; it fails when the result exceeds Bale's 64 byte limit
func (d *TypedData[T]) Encode(v T) (string, error) {
	rv := reflect.ValueOf(v)
	parts := []string{d.prefix}
	for _, i := range d.fields {
		f := rv.Field(i)
		switch f.Kind() {
		case reflect.String:
			parts = append(parts, escaper.Replace(f.String()))
		case reflect.Bool:
			if f.Bool() {
				parts = append(parts, "1")
			} else {
				parts = append(parts, "0")
			}
		case reflect.Float32, reflect.Float64:
			parts = append(parts, strconv.FormatFloat(f.Float(), 'g', -1, 64))
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			parts = append(parts, strconv.FormatInt(f.Int(), 10))
		default:
			parts = append(parts, strconv.FormatUint(f.Uint(), 10))
		}
	}
	out := strings.Join(parts, ":")
	if len(out) > 64 {
		return "", fmt.Errorf("%w: %q is %d bytes", ErrCallbackDataTooLong, out, len(out))
	}
	return out, nil
}

// Must is Encode that panics on error
func (d *TypedData[T]) Must(v T) string {
	s, err := d.Encode(v)
	if err != nil {
		panic(err)
	}
	return s
}

// Decode parses callback data produced by Encode
func (d *TypedData[T]) Decode(data string) (T, error) {
	var out T
	segs := strings.Split(data, ":")
	if len(segs) != len(d.fields)+1 || segs[0] != d.prefix {
		return out, fmt.Errorf("%w: %q", ErrBadData, data)
	}
	rv := reflect.ValueOf(&out).Elem()
	for n, i := range d.fields {
		raw := segs[n+1]
		f := rv.Field(i)
		var err error
		switch f.Kind() {
		case reflect.String:
			f.SetString(unescaper.Replace(raw))
		case reflect.Bool:
			switch raw {
			case "1":
				f.SetBool(true)
			case "0":
				f.SetBool(false)
			default:
				err = ErrBadData
			}
		case reflect.Float32, reflect.Float64:
			var x float64
			if x, err = strconv.ParseFloat(raw, 64); err == nil {
				f.SetFloat(x)
			}
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			var x int64
			if x, err = strconv.ParseInt(raw, 10, f.Type().Bits()); err == nil {
				f.SetInt(x)
			}
		default:
			var x uint64
			if x, err = strconv.ParseUint(raw, 10, f.Type().Bits()); err == nil {
				f.SetUint(x)
			}
		}
		if err != nil {
			return out, fmt.Errorf("%w: field %d of %q", ErrBadData, n+1, data)
		}
	}
	return out, nil
}

// Btn builds an inline button carrying the value; an encoding error surfaces when the message is sent
func (d *TypedData[T]) Btn(label string, v T) *InlineButtonBuilder {
	b := Btn(label)
	data, err := d.Encode(v)
	if err != nil {
		b.btn.err = err
		return b
	}
	return b.Data(data)
}

// Pattern is the route pattern for On().Callback(...)
func (d *TypedData[T]) Pattern() string { return d.prefix + ":*" }

// Handle wraps a typed handler; undecodable data answers with an alert and the handler is not called
func (d *TypedData[T]) Handle(fn func(c *Ctx, v T) error) Handler {
	return func(c *Ctx) {
		v, err := d.Decode(c.CallbackData())
		if err != nil {
			c.Log().Warn("undecodable callback data", "err", err)
			_ = c.Alert("این دکمه معتبر نیست.")
			return
		}
		if err := fn(c, v); err != nil {
			c.Bot.handleErr(c, err)
			c.Abort()
		}
	}
}
