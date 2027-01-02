package obfuscate

import "strings"

const (
	digits  = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
)

type compactTable struct {
	forward  map[string]string
	reverse  map[string]string
	counters map[string]int
}

func (table *compactTable) label(original, prefix string) string {
	if original == "" || prefix == "" {
		return original
	}

	if label, ok := table.forward[original]; ok {
		return label
	}

	for {
		index := table.counters[prefix]
		table.counters[prefix]++

		var label string

		if prefix == "." {
			// A package separator keeps frames visible to the runtime. Vary the
			// one-letter package as well, so the first 3,224 names fit in three bytes.
			label = string(letters[index%len(letters)]) + "." + compactToken(index/len(letters))
		} else {
			label = prefix + compactToken(index)
		}

		if _, ok := table.reverse[label]; ok || label == original {
			continue
		}

		table.forward[original] = label
		table.reverse[label] = original

		return label
	}
}

func newCompactTable() *compactTable {
	return &compactTable{
		forward:  make(map[string]string),
		reverse:  make(map[string]string),
		counters: make(map[string]int),
	}
}

func compactVisible(name string) bool {
	exported := func(value string) bool {
		return len(value) > 0 && value[0] >= 'A' && value[0] <= 'Z'
	}

	// This file is embedded in linkers built with Go 1.25 and later.
	index := strings.LastIndexByte(name, '.')
	if index < 0 {
		return exported(name)
	}

	return exported(strings.TrimPrefix(name[:index], "(*")) && exported(name[index+1:])
}

// Keep runtime classification prefixes, reflection stubs, special frames,
// and unqualified assembly helpers. See runtime/{preempt,stkframe,traceback}.go.
func compactPrefix(name string) string {
	switch name {
	case "main.main", "runtime.main", "runtime.goexit", "runtime.gopanic",
		"runtime.runFinalizers", "runtime.runCleanups", "runtime.handleAsyncEvent", "runtime.corostart",
		"reflect.makeFuncStub", "reflect.methodValueCall":
		return ""
	}

	switch {
	case strings.HasPrefix(name, "runtime."):
		if compactVisible(name[8:]) {
			return "runtime.X"
		}

		return "runtime.x"
	case strings.HasPrefix(name, "internal/runtime/atomic."):
		return "internal/runtime/atomic."
	case strings.HasPrefix(name, "internal/runtime/"):
		return "internal/runtime/p."
	case strings.HasPrefix(name, "reflect.Value."):
		if compactVisible(name[len("reflect.Value."):]) {
			return "reflect.Value.X"
		}

		return "reflect.Value.x"
	case strings.HasPrefix(name, "reflect."):
		return "reflect."
	case strings.Contains(name, "."):
		return "."
	default:
		return ""
	}
}

func compactToken(index int) string {
	var buffer [16]byte

	position := len(buffer)

	for {
		position--
		buffer[position] = digits[index%len(digits)]
		index = index/len(digits) - 1

		if index < 0 {
			return string(buffer[position:])
		}
	}
}
