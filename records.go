package main

// Reading the recorder addon's saved file and checking each record before it
// is sent. The checks mirror the site's own (worker/collect.js on
// foreverjournal.pro), so the app never sends what the site would throw away.

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Record is one line of ForeverDungeonJournalCollect.records.
type Record struct {
	S    int64           // the record's number, counted up by the addon
	JSON json.RawMessage // the checked record, trimmed to the fields the site keeps
	OK   bool            // false: not a record the site accepts, so it is left out
}

var (
	startVar     = regexp.MustCompile(`ForeverDungeonJournalCollect\s*=\s*\{`)
	startRecords = regexp.MustCompile(`\[\s*"records"\s*\]\s*=\s*\{`)
)

// parseRecords reads the records list out of the saved file. WoW writes it as
//
//	ForeverDungeonJournalCollect = {
//	["records"] = {
//	"{...json...}", -- [1]
//	},
//
// Each entry is a Lua string holding one JSON record.
func parseRecords(data []byte) ([]Record, error) {
	loc := startVar.FindIndex(data)
	if loc == nil {
		return nil, nil // the addon hasn't saved anything yet
	}
	rest := data[loc[1]:]
	r := startRecords.FindIndex(rest)
	if r == nil {
		return nil, nil
	}
	p := &luaReader{b: rest, i: r[1]}
	var out []Record
	for {
		p.skip()
		if p.i >= len(p.b) {
			return nil, errors.New("records table not closed")
		}
		switch c := p.b[p.i]; {
		case c == '}':
			return out, nil
		case c == ',' || c == ';':
			p.i++
		case c == '[':
			// an explicit index: [12] = "..."
			end := bytes.IndexByte(p.b[p.i:], ']')
			if end < 0 {
				return nil, errors.New("bad index in records table")
			}
			p.i += end + 1
			p.skip()
			if p.i >= len(p.b) || p.b[p.i] != '=' {
				return nil, errors.New("bad index in records table")
			}
			p.i++
		case c == '"' || c == '\'':
			s, err := p.str()
			if err != nil {
				return nil, err
			}
			out = append(out, checkRecord([]byte(s)))
		default:
			// a value that isn't a string (nil, a number, a table): skip it
			if err := p.skipValue(); err != nil {
				return nil, err
			}
		}
	}
}

type luaReader struct {
	b []byte
	i int
}

// skip passes over white space and -- comments.
func (p *luaReader) skip() {
	for p.i < len(p.b) {
		c := p.b[p.i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			p.i++
			continue
		}
		if c == '-' && p.i+1 < len(p.b) && p.b[p.i+1] == '-' {
			nl := bytes.IndexByte(p.b[p.i:], '\n')
			if nl < 0 {
				p.i = len(p.b)
			} else {
				p.i += nl + 1
			}
			continue
		}
		return
	}
}

// skipValue passes over one non-string value, nested tables included.
func (p *luaReader) skipValue() error {
	depth := 0
	for p.i < len(p.b) {
		c := p.b[p.i]
		switch {
		case c == '"' || c == '\'':
			if _, err := p.str(); err != nil {
				return err
			}
			continue
		case c == '{':
			depth++
		case c == '}':
			if depth == 0 {
				return nil
			}
			depth--
			if depth == 0 {
				p.i++
				return nil
			}
		case (c == ',' || c == ';') && depth == 0:
			return nil
		}
		p.i++
	}
	return errors.New("records table not closed")
}

// str reads a quoted Lua string with its escapes.
func (p *luaReader) str() (string, error) {
	q := p.b[p.i]
	p.i++
	var sb strings.Builder
	for p.i < len(p.b) {
		c := p.b[p.i]
		p.i++
		if c == q {
			return sb.String(), nil
		}
		if c == '\n' {
			return "", errors.New("line break inside a string")
		}
		if c != '\\' {
			sb.WriteByte(c)
			continue
		}
		if p.i >= len(p.b) {
			break
		}
		e := p.b[p.i]
		p.i++
		switch e {
		case 'n', '\n':
			sb.WriteByte('\n')
		case 'r':
			sb.WriteByte('\r')
		case 't':
			sb.WriteByte('\t')
		case 'a':
			sb.WriteByte('\a')
		case 'b':
			sb.WriteByte('\b')
		case 'f':
			sb.WriteByte('\f')
		case 'v':
			sb.WriteByte('\v')
		case 'z':
			for p.i < len(p.b) && strings.IndexByte(" \t\r\n", p.b[p.i]) >= 0 {
				p.i++
			}
		case 'x':
			if p.i+2 > len(p.b) {
				return "", errors.New("bad \\x escape")
			}
			v, err := strconv.ParseUint(string(p.b[p.i:p.i+2]), 16, 8)
			if err != nil {
				return "", errors.New("bad \\x escape")
			}
			sb.WriteByte(byte(v))
			p.i += 2
		default:
			if e >= '0' && e <= '9' {
				n := int(e - '0')
				for k := 0; k < 2 && p.i < len(p.b) && p.b[p.i] >= '0' && p.b[p.i] <= '9'; k++ {
					n = n*10 + int(p.b[p.i]-'0')
					p.i++
				}
				if n > 255 {
					return "", errors.New("bad decimal escape")
				}
				sb.WriteByte(byte(n))
			} else {
				sb.WriteByte(e) // \\ \" \' and anything else stand for themselves
			}
		}
	}
	return "", errors.New("string not closed")
}

// ------------------------------------------------------------ checks

var (
	kinds   = set("loot", "kill", "unit", "qa", "qt", "qo")
	ranks   = set("worldboss", "rareelite", "elite", "rare", "normal", "trivial", "minus")
	locales = set("enUS", "enGB", "deDE", "frFR", "esES", "esMX", "itIT", "ptBR", "ruRU", "koKR", "zhCN", "zhTW")
	// Creature-0-<server>-<instance map>-<zone>-<creature ID>-<spawn>. The
	// numbers can be long (a Blackrock Depths corpse had an 8-digit zone part).
	guidPattern = regexp.MustCompile(`^(Creature|Vehicle|GameObject)-0-(\d{1,10})-(\d{1,10})-(\d{1,10})-(\d{1,10})-([0-9A-F]{6,16})$`)
)

func set(v ...string) map[string]bool {
	m := map[string]bool{}
	for _, s := range v {
		m[s] = true
	}
	return m
}

// intOf returns v as a whole number in [min, max].
func intOf(v any, min, max int64) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	if err != nil {
		f, ferr := n.Float64()
		if ferr != nil || f != float64(int64(f)) {
			return 0, false
		}
		i = int64(f)
	}
	return i, i >= min && i <= max
}

// strOf: a non-empty string of at most max characters, counted the way the
// site's JavaScript counts them (UTF-16), so both agree on long names.
func strOf(v any, max int) (string, bool) {
	s, ok := v.(string)
	n := len(utf16.Encode([]rune(s)))
	return s, ok && n > 0 && n <= max
}

// itemList checks [[itemID, count, rarity?, name?], ...]; nil means the list
// is bad. Rarity (0-7, -1 unknown) and the item's name (as the loot window
// shows it) are optional: when they don't fit they are dropped, not the item.
func itemList(v any) [][]any {
	if v == nil {
		return [][]any{}
	}
	list, ok := v.([]any)
	if !ok || len(list) > 40 {
		return nil
	}
	out := [][]any{}
	for _, e := range list {
		row, ok := e.([]any)
		if !ok || len(row) < 2 {
			return nil
		}
		item, ok1 := intOf(row[0], 1, 9999999)
		count, ok2 := intOf(row[1], 0, 10000)
		if !ok1 || !ok2 {
			return nil
		}
		kept := []any{item, count}
		quality := int64(-1)
		if len(row) > 2 {
			if q, ok := intOf(row[2], -1, 7); ok {
				quality = q
			}
		}
		name := ""
		if len(row) > 3 {
			if n, ok := strOf(row[3], 100); ok {
				name = n
			}
		}
		if quality >= 0 || name != "" {
			kept = append(kept, quality)
		}
		if name != "" {
			kept = append(kept, name)
		}
		out = append(out, kept)
	}
	return out
}

// checkRecord checks one JSON record the way the site does and keeps only the
// fields the site stores.
func checkRecord(raw []byte) Record {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var r map[string]any
	if err := dec.Decode(&r); err != nil || r == nil {
		return Record{}
	}
	s, _ := intOf(r["s"], 1, 1<<53)
	rec := Record{S: s}
	k, _ := r["k"].(string)
	if !kinds[k] {
		return rec
	}
	t, ok := intOf(r["t"], 1735689600, 1<<40) // from 2025 on
	if !ok {
		return rec
	}
	out := map[string]any{"k": k, "t": t}
	if loc, _ := r["loc"].(string); locales[loc] {
		out["loc"] = loc
	}
	if pl, ok := intOf(r["pl"], 1, 80); ok {
		out["pl"] = pl
	}
	if b, ok := intOf(r["b"], 1, 999999); ok {
		out["b"] = b
	}

	switch k {
	case "loot", "kill":
		g, _ := r["g"].(string)
		m := guidPattern.FindStringSubmatch(g)
		n, okN := intOf(r["n"], 1, 9999999)
		mapID, okM := intOf(r["m"], 1, 9999999)
		if m == nil || !okN || !okM {
			return rec
		}
		if gn, _ := strconv.ParseInt(m[5], 10, 64); gn != n {
			return rec
		}
		if gm, _ := strconv.ParseInt(m[3], 10, 64); gm != mapID {
			return rec
		}
		out["g"], out["n"], out["m"] = g, n, mapID
		if d, ok := intOf(r["d"], 0, 255); ok {
			out["d"] = d
		}
		if k == "kill" {
			if boss, _ := intOf(r["boss"], 1, 1); boss == 1 {
				out["boss"] = 1
			}
			break
		}
		o, _ := intOf(r["o"], 1, 1)
		if (m[1] == "GameObject") != (o == 1) {
			return rec
		}
		list := itemList(r["i"])
		if list == nil {
			return rec
		}
		if o == 1 {
			out["o"] = 1
		}
		out["i"] = list
		if money, _ := intOf(r["money"], 1, 1); money == 1 {
			out["money"] = 1
		}
		if o != 1 {
			if nm, ok := strOf(r["nm"], 80); ok {
				out["nm"] = nm // the mob's name, in the player's language
			}
		}
	case "unit":
		n, ok1 := intOf(r["n"], 1, 9999999)
		lv, ok2 := intOf(r["lv"], -1, 100)
		mapID, ok3 := intOf(r["m"], 1, 9999999)
		if !ok1 || !ok2 || !ok3 {
			return rec
		}
		out["n"], out["lv"], out["m"] = n, lv, mapID
		if rank, _ := r["r"].(string); ranks[rank] {
			out["r"] = rank
		}
		if h, _ := intOf(r["h"], 1, 1); h == 1 {
			out["h"] = 1
		}
		if nm, ok := strOf(r["nm"], 80); ok {
			out["nm"] = nm
		}
	default: // quests
		q, ok := intOf(r["q"], 1, 9999999)
		if !ok {
			return rec
		}
		out["q"] = q
		for _, key := range []string{"gn", "tn", "si", "lv", "grp", "xp", "mo", "gx", "gm", "m", "d"} {
			if v, ok := intOf(r[key], -1, 99999999); ok {
				out[key] = v
			}
		}
		for _, key := range []string{"go", "to"} {
			if v, _ := intOf(r[key], 1, 1); v == 1 {
				out[key] = 1
			}
		}
		if ti, ok := strOf(r["ti"], 200); ok {
			out["ti"] = ti
		}
		if ob, ok := strOf(r["ob"], 2000); ok {
			out["ob"] = ob
		} else if list, ok := r["ob"].([]any); ok && len(list) <= 20 {
			good := true
			for _, o := range list {
				if s, ok := o.(string); !ok || len(utf16.Encode([]rune(s))) > 300 {
					good = false
				}
			}
			if good {
				out["ob"] = list
			}
		}
		for _, key := range []string{"r", "ch"} {
			if list := itemList(r[key]); len(list) > 0 {
				out[key] = list
			}
		}
		if list, ok := r["p"].([]any); ok && len(list) <= 3 {
			good := true
			for _, v := range list {
				n, ok := v.(json.Number)
				f, err := n.Float64()
				if !ok || err != nil || f < 0 || f > 100000 {
					good = false
				}
			}
			if good {
				out["p"] = list
			}
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return rec
	}
	rec.JSON, rec.OK = b, true
	return rec
}
