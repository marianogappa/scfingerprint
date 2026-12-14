// Command openset measures scfingerprint's false-positive behaviour when the
// probe is not a catalog player, using every local ladder replay's two sides.
package main

import (
	"bufio"
	"encoding/gob"
	"log"
	"os"
	"strconv"
	"strings"
)

func itoa(a int64) string { return strconv.FormatInt(a, 10) }

func loadRows(path string) []Row {
	f, err := os.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var rows []Row
	if err := gob.NewDecoder(bufio.NewReader(f)).Decode(&rows); err != nil {
		log.Fatal(err)
	}
	return rows
}

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: openset extract OUT name=manifest... [sb=dir,dir] | openset <analysis> ROWS")
	}
	switch os.Args[1] {
	case "extract":
		var sources, sb []string
		for _, a := range os.Args[3:] {
			if strings.HasPrefix(a, "sb=") {
				sb = strings.Split(strings.TrimPrefix(a, "sb="), ",")
				continue
			}
			sources = append(sources, a)
		}
		runExtract(os.Args[2], sources, sb)
	default:
		runAnalysis(os.Args[1], os.Args[2:])
	}
}
