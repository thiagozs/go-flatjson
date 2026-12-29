package examples

import (
	"encoding/json"
	"slices"
	"testing"

	flatjson "github.com/thiagozs/go-flatjson"
)

type person struct {
	Name     string `json:"name"`
	LastName string `json:"last_name"`
	Age      int    `json:"age"`
}

func people() []person {
	return []person{
		{Name: "jones", LastName: "doom", Age: 33},
		{Name: "belus", LastName: "dimas", Age: 21},
	}
}

func TestStandardJSON(t *testing.T) {
	input := people()
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("JSON (%d bytes): %s", len(data), data)
	var output []person
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(input, output) {
		t.Fatalf("got %+v, want %+v", output, input)
	}
}

func TestFlatJSON(t *testing.T) {
	input := people()
	data, err := flatjson.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("FlatJSON (%d bytes): %s", len(data), data)
	const want = `{"columns":["name","last_name","age"],"lines":["jones","doom",33,"belus","dimas",21]}`
	if string(data) != want {
		t.Fatalf("got %s, want %s", data, want)
	}
	var output []person
	if err := flatjson.Unmarshal(data, &output); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(input, output) {
		t.Fatalf("got %+v, want %+v", output, input)
	}
}
