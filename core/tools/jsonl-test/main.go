// jsonl-test reads Claude Code's conversation history from ~/.claude/projects/
// and prints the structure of the most recently modified conversation file.
// Run on Windows: go run ./tools/jsonl-test/
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}

	root := filepath.Join(home, ".claude", "projects")
	fmt.Printf("scanning %s\n\n", root)

	// Collect all .jsonl files with their mod times.
	type entry struct {
		path    string
		modTime int64
	}
	var files []entry

	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if strings.HasSuffix(path, ".jsonl") {
			files = append(files, entry{path, info.ModTime().UnixNano()})
		}
		return nil
	})

	if len(files) == 0 {
		fmt.Println("no .jsonl files found")
		return
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime > files[j].modTime
	})

	target := files[0].path
	fmt.Printf("most recent: %s\n\n", target)

	f, err := os.Open(target)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)

	line := 0
	for scanner.Scan() {
		line++
		var msg map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			fmt.Printf("line %d: parse error: %v\n", line, err)
			continue
		}

		// Print top-level keys and a short content preview.
		msgType, _ := msg["type"].(string)
		role := ""
		preview := ""

		if inner, ok := msg["message"].(map[string]any); ok {
			role, _ = inner["role"].(string)
			if contents, ok := inner["content"].([]any); ok && len(contents) > 0 {
				if block, ok := contents[0].(map[string]any); ok {
					if text, ok := block["text"].(string); ok {
						preview = strings.ReplaceAll(text, "\n", " ")
						if len(preview) > 120 {
							preview = preview[:120] + "..."
						}
					} else {
						// tool use or other block type
						preview = fmt.Sprintf("[%v]", block["type"])
					}
				}
			}
		}

		keys := make([]string, 0, len(msg))
		for k := range msg {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		fmt.Printf("line %3d  type=%-12s role=%-10s keys=%v\n", line, msgType, role, keys)
		if preview != "" {
			fmt.Printf("          %s\n", preview)
		}
	}

	if err := scanner.Err(); err != nil {
		log.Fatal(err)
	}
}
