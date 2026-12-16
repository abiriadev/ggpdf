package pdfium

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gen2brain/folio/syntax"
)

// trim makes PDFium's incremental update of the file original smaller:
// saved is original with the update appended. PDFium writes in its update
// every object it has parsed, the fonts and content of each page it drew
// among them, and not only the ones that changed; trim keeps only the
// objects that are new or that changed, and writes the update again with
// them alone. It returns saved itself when it cannot be sure of doing
// that right: for an encrypted file, one it cannot read, or one with an
// object of a generation other than 0, since PDFium writes such an object
// anew as one of generation 0, which trim would not tell from it.
func trim(original, saved []byte) []byte {
	if !bytes.HasPrefix(saved, original) || reused.Match(original) {
		return saved
	}
	before, err := syntax.Load(slices.Clone(original), "")
	if err != nil {
		return saved
	}
	defer before.Close()
	after, err := syntax.Load(slices.Clone(saved), "")
	if err != nil {
		return saved
	}
	defer after.Close()
	trailer := after.Trailer()
	if _, ok := trailer["Encrypt"]; ok {
		return saved
	}
	prev, ok := trailer["Prev"].(syntax.Integer)
	if !ok {
		return saved
	}
	size, ok := trailer["Size"].(syntax.Integer)
	if !ok {
		return saved
	}

	var out bytes.Buffer
	out.Write(original)
	if !bytes.HasSuffix(original, []byte("\n")) {
		out.WriteByte('\n')
	}
	offsets := map[uint32]entry{}
	for _, ref := range written(saved[len(original):]) {
		num := ref.Num
		now := after.Resolve(ref)
		if now == nil {
			continue
		}
		// The update's own cross-references are written anew below.
		if s, ok := now.(*syntax.Stream); ok && s.Dict["Type"] == syntax.Name("XRef") {
			continue
		}
		if int64(num) < int64(size) && same(before, before.Resolve(ref), now) {
			continue
		}
		offsets[num] = entry{at: out.Len(), gen: ref.Gen}
		fmt.Fprintf(&out, "%d %d obj\n", num, ref.Gen)
		if err := encode(&out, now); err != nil {
			return saved
		}
		out.WriteString("\nendobj\n")
	}

	if len(offsets) == 0 {
		// Nothing changed.
		return original
	}
	tail := syntax.Dict{"Size": size, "Prev": prev}
	for _, key := range []syntax.Name{"Root", "Info", "ID"} {
		if v, ok := trailer[key]; ok {
			tail[key] = v
		}
	}
	if classic(original, int(prev)) {
		xrefTable(&out, offsets, tail)
	} else {
		xrefStream(&out, offsets, tail)
	}
	return out.Bytes()
}

var objHeader = regexp.MustCompile(`(?m)^(\d+) (\d+) obj\b`)

// reused finds an object of a generation other than 0. One found where
// there is none, in a stream, only leaves an update as PDFium wrote it.
var reused = regexp.MustCompile(`\b\d+ 0*[1-9]\d* obj\b`)

// entry is where an object of an update starts, and its generation.
type entry struct {
	at  int
	gen uint16
}

// written are the objects an update holds, in the order they are first
// written. One read from inside a stream is one more to compare, and does
// no harm.
func written(update []byte) []syntax.Ref {
	var refs []syntax.Ref
	seen := map[syntax.Ref]bool{}
	for _, m := range objHeader.FindAllSubmatch(update, -1) {
		n, err := strconv.ParseUint(string(m[1]), 10, 32)
		if err != nil || n == 0 {
			continue
		}
		g, err := strconv.ParseUint(string(m[2]), 10, 16)
		if err != nil {
			continue
		}
		ref := syntax.Ref{Num: uint32(n), Gen: uint16(g)}
		if !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	return refs
}

// same reports whether two objects say the same, the second written
// anew: values compared, references by what they name, streams by their
// dictionaries and their bytes as stored.
func same(f *syntax.File, a, b syntax.Object) bool {
	switch a := a.(type) {
	case nil:
		return b == nil
	case syntax.Dict:
		b, ok := b.(syntax.Dict)
		if !ok || len(a) != len(b) {
			return false
		}
		for k, v := range a {
			w, ok := b[k]
			if !ok || !same(f, v, w) {
				return false
			}
		}
		return true
	case syntax.Array:
		b, ok := b.(syntax.Array)
		if !ok || len(a) != len(b) {
			return false
		}
		for i := range a {
			if !same(f, a[i], b[i]) {
				return false
			}
		}
		return true
	case syntax.String:
		b, ok := b.(syntax.String)
		return ok && bytes.Equal(a, b)
	case *syntax.Stream:
		b, ok := b.(*syntax.Stream)
		if !ok {
			return false
		}
		da, db := maps(a.Dict), maps(b.Dict)
		delete(da, "Length")
		delete(db, "Length")
		if same(f, da, db) {
			ra, err := a.Raw()
			if err != nil {
				return false
			}
			rb, err := b.Raw()
			return err == nil && bytes.Equal(ra, rb)
		}
		// PDFium compresses a stream it writes that was not, which says
		// the same in other bytes.
		for _, k := range []syntax.Name{"Filter", "DecodeParms"} {
			delete(da, k)
			delete(db, k)
		}
		if !same(f, da, db) {
			return false
		}
		ra, err := a.Data()
		if err != nil {
			return false
		}
		rb, err := b.Data()
		return err == nil && bytes.Equal(ra, rb)
	case syntax.Integer:
		// A whole number may be written either way.
		switch b := b.(type) {
		case syntax.Integer:
			return a == b
		case syntax.Real:
			return float64(a) == float64(b)
		}
		return false
	case syntax.Real:
		switch b := b.(type) {
		case syntax.Real:
			return math.Abs(float64(a)-float64(b)) < 1e-6
		case syntax.Integer:
			return math.Abs(float64(a)-float64(b)) < 1e-6
		}
		return false
	default:
		return a == b
	}
}

func maps(d syntax.Dict) syntax.Dict {
	c := make(syntax.Dict, len(d))
	for k, v := range d {
		c[k] = v
	}
	return c
}

// encode writes an object as PDF.
func encode(w *bytes.Buffer, o syntax.Object) error {
	switch o := o.(type) {
	case nil:
		w.WriteString("null")
	case syntax.Bool:
		w.WriteString(strconv.FormatBool(bool(o)))
	case syntax.Integer:
		w.WriteString(strconv.FormatInt(int64(o), 10))
	case syntax.Real:
		v := float64(o)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("ggpdf/pdfium: no number in PDF for %v", v)
		}
		s := strconv.FormatFloat(v, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			// Without a point it would read as a whole number, too large
			// for one.
			s += ".0"
		}
		w.WriteString(s)
	case syntax.Name:
		writeName(w, o)
	case syntax.String:
		w.WriteByte('<')
		w.WriteString(hex.EncodeToString(o))
		w.WriteByte('>')
	case syntax.Ref:
		fmt.Fprintf(w, "%d %d R", o.Num, o.Gen)
	case syntax.Array:
		w.WriteByte('[')
		for i, v := range o {
			if i > 0 {
				w.WriteByte(' ')
			}
			if err := encode(w, v); err != nil {
				return err
			}
		}
		w.WriteByte(']')
	case syntax.Dict:
		return writeDict(w, o)
	case *syntax.Stream:
		raw, err := o.Raw()
		if err != nil {
			return err
		}
		d := maps(o.Dict)
		d["Length"] = syntax.Integer(len(raw))
		if err := writeDict(w, d); err != nil {
			return err
		}
		w.WriteString("\nstream\r\n")
		w.Write(raw)
		w.WriteString("\r\nendstream")
	default:
		return fmt.Errorf("an object of type %T", o)
	}
	return nil
}

func writeDict(w *bytes.Buffer, d syntax.Dict) error {
	keys := make([]syntax.Name, 0, len(d))
	for k, v := range d {
		if v != nil {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	w.WriteString("<<")
	for _, k := range keys {
		writeName(w, k)
		w.WriteByte(' ')
		if err := encode(w, d[k]); err != nil {
			return err
		}
	}
	w.WriteString(">>")
	return nil
}

// writeName writes a name, escaping what may not stand in one as #xx.
func writeName(w *bytes.Buffer, n syntax.Name) {
	w.WriteByte('/')
	for i := 0; i < len(n); i++ {
		c := n[i]
		if c <= ' ' || c >= 0x7f || bytes.IndexByte([]byte("#()<>[]{}/%"), c) >= 0 {
			fmt.Fprintf(w, "#%02X", c)
			continue
		}
		w.WriteByte(c)
	}
}

// classic reports whether the cross-reference section at offset of a
// file is a table rather than a stream.
func classic(file []byte, offset int) bool {
	return offset >= 0 && offset < len(file) && bytes.HasPrefix(bytes.TrimLeft(file[offset:], " \t\r\n"), []byte("xref"))
}

// runs are the object numbers of offsets in runs of consecutive numbers:
// each its first number and how many.
func runs(offsets map[uint32]entry) [][2]uint32 {
	nums := make([]uint32, 0, len(offsets))
	for n := range offsets {
		nums = append(nums, n)
	}
	slices.Sort(nums)
	var out [][2]uint32
	for _, n := range nums {
		if l := len(out); l > 0 && out[l-1][0]+out[l-1][1] == n {
			out[l-1][1]++
			continue
		}
		out = append(out, [2]uint32{n, 1})
	}
	return out
}

// xrefTable ends an update with a cross-reference table and a trailer.
func xrefTable(w *bytes.Buffer, offsets map[uint32]entry, trailer syntax.Dict) {
	start := w.Len()
	w.WriteString("xref\n")
	for _, r := range runs(offsets) {
		fmt.Fprintf(w, "%d %d\n", r[0], r[1])
		for n := r[0]; n < r[0]+r[1]; n++ {
			fmt.Fprintf(w, "%010d %05d n\r\n", offsets[n].at, offsets[n].gen)
		}
	}
	w.WriteString("trailer\n")
	writeDict(w, trailer)
	fmt.Fprintf(w, "\nstartxref\n%d\n%%%%EOF\n", start)
}

// xrefStream ends an update with a cross-reference stream, as a file
// whose cross-references are streams takes.
func xrefStream(w *bytes.Buffer, offsets map[uint32]entry, trailer syntax.Dict) {
	size := uint32(trailer["Size"].(syntax.Integer))
	self := size
	offsets[self] = entry{at: w.Len()}
	width := 1
	for _, e := range offsets {
		for e.at >= 1<<(8*width) {
			width++
		}
	}
	var entries bytes.Buffer
	var index syntax.Array
	for _, r := range runs(offsets) {
		index = append(index, syntax.Integer(r[0]), syntax.Integer(r[1]))
		for n := r[0]; n < r[0]+r[1]; n++ {
			entries.WriteByte(1)
			var b [8]byte
			binary.BigEndian.PutUint64(b[:], uint64(offsets[n].at))
			entries.Write(b[8-width:])
			entries.Write([]byte{byte(offsets[n].gen >> 8), byte(offsets[n].gen)})
		}
	}
	d := maps(trailer)
	d["Type"] = syntax.Name("XRef")
	d["Size"] = syntax.Integer(size + 1)
	d["Index"] = index
	d["W"] = syntax.Array{syntax.Integer(1), syntax.Integer(width), syntax.Integer(2)}
	d["Length"] = syntax.Integer(entries.Len())
	fmt.Fprintf(w, "%d 0 obj\n", self)
	writeDict(w, d)
	w.WriteString("\nstream\r\n")
	w.Write(entries.Bytes())
	w.WriteString("\r\nendstream\nendobj\n")
	fmt.Fprintf(w, "startxref\n%d\n%%%%EOF\n", offsets[self].at)
}
