package demo

import (
	"fmt"
	"strings"
)

// repoFiles returns the files of the repo, which is a small program that prints a list of plants.
func repoFiles() map[string]string {
	var plants strings.Builder
	plants.WriteString("name,person\n")
	for i := range 40 {
		fmt.Fprintf(&plants, "Plant %d,%s\n", i+1, []string{"Ada", "Grace", "Linus", "Barbara"}[i%4])
	}
	return map[string]string{
		"README.md":  "# Garden\n\nPrints the plants of the office and who waters them. The list stands in `plants.csv`.\n\n    go run .\n",
		"AGENTS.md":  "# Rules\n\n- Go standard library only.\n- `go test ./...` must pass.\n",
		"go.mod":     "module example.com/garden\n\ngo 1.26\n",
		"plants.csv": plants.String(),
		"main.go":    mainFile,
		"plants.go":  plantsFile,
	}
}

const mainFile = `package main

import (
	"fmt"
	"log"
)

func main() {
	plants, err := ReadPlants("plants.csv")
	if err != nil {
		log.Fatal(err)
	}
	for _, p := range plants {
		fmt.Printf("%s: %s\n", p.Name, p.Person)
	}
}
`

const plantsFile = `package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"os"
)

// Plant is one line of plants.csv.
type Plant struct {
	Name   string
	Person string // who waters it
}

// ReadPlants reads all plants from the file and does not change it.
func ReadPlants(path string) ([]Plant, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open the plants: %w", err)
	}
	defer f.Close()
	lines, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("read the plants: %w", err)
	}
	if len(lines) == 0 {
		return nil, errors.New("the file of the plants is empty")
	}
	var plants []Plant
	for _, line := range lines[1:] {
		plants = append(plants, Plant{Name: line[0], Person: line[1]})
	}
	return plants, nil
}
`
