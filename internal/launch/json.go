package launch

import (
	"errors"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

// parseCommands reads commands.json's one shape, an object of objects of
// strings, without encoding/json: the shim stays small (encoding/json
// and reflect would add about a megabyte).
func parseCommands(data []byte) (map[string]map[string]string, error) {
	reader := &jsonReader{data: data}
	result := map[string]map[string]string{}
	err := reader.object(func(version string) error {
		paths := map[string]string{}
		result[version] = paths
		return reader.object(func(command string) error {
			path, err := reader.string()
			paths[command] = path
			return err
		})
	})
	if err != nil {
		return nil, err
	}
	if reader.space(); reader.at < len(reader.data) {
		return nil, errors.New("more after the object")
	}
	return result, nil
}

type jsonReader struct {
	data []byte
	at   int
}

var errSyntax = errors.New("not JSON of the form {\"<version>\": {\"<command>\": \"<path>\"}}")

func (thisRef *jsonReader) space() {
	for thisRef.at < len(thisRef.data) {
		switch thisRef.data[thisRef.at] {
		case ' ', '\t', '\n', '\r':
			thisRef.at++
		default:
			return
		}
	}
}

func (thisRef *jsonReader) expect(c byte) bool {
	thisRef.space()
	if thisRef.at < len(thisRef.data) && thisRef.data[thisRef.at] == c {
		thisRef.at++
		return true
	}
	return false
}

// object reads an object, calling member after each name and its colon to
// read the value.
func (thisRef *jsonReader) object(member func(name string) error) error {
	if !thisRef.expect('{') {
		return errSyntax
	}
	if thisRef.expect('}') {
		return nil
	}
	for {
		name, err := thisRef.string()
		if err != nil {
			return err
		}
		if !thisRef.expect(':') {
			return errSyntax
		}
		if err := member(name); err != nil {
			return err
		}
		if thisRef.expect('}') {
			return nil
		}
		if !thisRef.expect(',') {
			return errSyntax
		}
	}
}

func (thisRef *jsonReader) string() (string, error) {
	if !thisRef.expect('"') {
		return "", errSyntax
	}
	var out []byte
	for thisRef.at < len(thisRef.data) {
		c := thisRef.data[thisRef.at]
		thisRef.at++
		switch {
		case c == '"':
			if !utf8.Valid(out) {
				return "", errSyntax
			}
			return string(out), nil
		case c < 0x20:
			return "", errSyntax
		case c != '\\':
			out = append(out, c)
			continue
		}
		if thisRef.at >= len(thisRef.data) {
			return "", errSyntax
		}
		escape := thisRef.data[thisRef.at]
		thisRef.at++
		switch escape {
		case '"', '\\', '/':
			out = append(out, escape)
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'u':
			r, ok := thisRef.hex4()
			if !ok {
				return "", errSyntax
			}
			if utf16.IsSurrogate(r) {
				if thisRef.at+1 < len(thisRef.data) && thisRef.data[thisRef.at] == '\\' && thisRef.data[thisRef.at+1] == 'u' {
					thisRef.at += 2
					low, ok := thisRef.hex4()
					if !ok {
						return "", errSyntax
					}
					r = utf16.DecodeRune(r, low)
				} else {
					r = utf8.RuneError
				}
			}
			out = utf8.AppendRune(out, r)
		default:
			return "", errSyntax
		}
	}
	return "", errSyntax
}

func (thisRef *jsonReader) hex4() (rune, bool) {
	if thisRef.at+4 > len(thisRef.data) {
		return 0, false
	}
	value, err := strconv.ParseUint(string(thisRef.data[thisRef.at:thisRef.at+4]), 16, 32)
	thisRef.at += 4
	return rune(value), err == nil
}
