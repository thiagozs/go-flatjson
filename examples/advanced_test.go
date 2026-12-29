package examples

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	flatjson "github.com/thiagozs/go-flatjson"
)

type orderItem struct {
	SKU      string      `json:"sku"`
	Quantity int         `json:"quantity"`
	Price    json.Number `json:"unit_price"`
}

type order struct {
	ID      uint64            `json:"order_id"`
	Created time.Time         `json:"created_at"`
	Items   []orderItem       `json:"items"`
	Labels  map[string]string `json:"labels"`
	Paid    bool              `json:"paid"`
}

func TestNestedOrders(t *testing.T) {
	created := time.Date(2026, 6, 1, 12, 30, 0, 0, time.UTC)
	orders := []order{
		{ID: 9007199254740993, Created: created, Items: []orderItem{{"A1", 2, "19.90"}, {"B2", 1, "0.000000000000000001"}}, Labels: map[string]string{"channel": "web", "city": "São Paulo"}, Paid: true},
		{ID: 9007199254740994, Created: created.Add(time.Minute), Items: []orderItem{}, Labels: nil},
	}
	standard, err := json.Marshal(orders)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("JSON (%d bytes): %s", len(standard), standard)
	var restored []order
	if err := json.Unmarshal(standard, &restored); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(restored, orders) {
		t.Fatalf("JSON changed the orders: %+v", restored)
	}
	for _, mode := range []flatjson.Mode{flatjson.ModeFlat, flatjson.ModeRow, flatjson.ModeColumn} {
		t.Run(string(mode), func(t *testing.T) {
			data, err := flatjson.Encode(orders, flatjson.WithMode(mode))
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s (%d bytes): %s", mode, len(data), data)
			got, err := flatjson.Decode[order](data)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, restored) {
				t.Fatalf("orders changed: %+v", got)
			}
		})
	}
}

func TestPartialProfileUpdates(t *testing.T) {
	// An absent email leaves it unchanged. An explicit null clears it.
	input := []byte(`[{"id":1,"email":"a@example.com"},{"id":2},{"id":3,"email":null}]`)
	packed, err := flatjson.Pack(input, flatjson.WithUnion(true), flatjson.WithMissing(flatjson.MissingPresence))
	if err != nil {
		t.Fatal(err)
	}
	restored, err := flatjson.Unpack(packed)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("With presence: %s\nRestored: %s", packed, restored)
	var want, got []map[string]json.RawMessage
	if err := json.Unmarshal(input, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(restored, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("property presence changed: %s", restored)
	}
}

type reading struct {
	Device      string  `json:"device_identifier"`
	Timestamp   int64   `json:"timestamp_unix_seconds"`
	Temperature float64 `json:"temperature_celsius"`
	Online      bool    `json:"connection_active"`
}

func TestSensorSchemaReuse(t *testing.T) {
	schema, err := flatjson.SchemaFor[reading]()
	if err != nil {
		t.Fatal(err)
	}
	schema.ID = "sensor.v1"
	registration, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Registration: %s", registration)
	sender, receiver := flatjson.NewRegistry(8), flatjson.NewRegistry(8)
	if err := sender.Register(schema); err != nil {
		t.Fatal(err)
	}
	var received flatjson.Schema
	if err := json.Unmarshal(registration, &received); err != nil {
		t.Fatal(err)
	}
	if err := receiver.Register(received); err != nil {
		t.Fatal(err)
	}
	for _, batch := range [][]reading{
		{{"A", 1800000000, 22.5, true}, {"B", 1800000000, 24, true}},
		{{"A", 1800000060, 23, true}},
	} {
		data, err := flatjson.Encode(batch, flatjson.WithRegistry(sender), flatjson.WithSchemaReference(schema.ID))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("Data: %s", data)
		if flatjson.Valid(data) {
			t.Fatal("unexpected resolution without a registry")
		}
		got, err := flatjson.Decode[reading](data, flatjson.WithRegistry(receiver))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, batch) {
			t.Fatalf("readings changed: %+v", got)
		}
	}
}

func TestCompareSensorPayloads(t *testing.T) {
	readings := make([]reading, 1000)
	for i := range readings {
		readings[i] = reading{fmt.Sprintf("device-%02d", i%10), 1800000000 + int64(i), float64(200+i%50) / 10, i%13 != 0}
	}
	standard, err := json.Marshal(readings)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("JSON: %d records, %d bytes", len(readings), len(standard))
	for _, mode := range []flatjson.Mode{flatjson.ModeFlat, flatjson.ModeRow, flatjson.ModeColumn} {
		data, err := flatjson.Encode(readings, flatjson.WithMode(mode))
		if err != nil {
			t.Fatal(err)
		}
		got, err := flatjson.Decode[reading](data)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, readings) {
			t.Fatalf("%s changed readings", mode)
		}
		savings := 100 * float64(len(standard)-len(data)) / float64(len(standard))
		t.Logf("%s: %d bytes, %.2f%% savings", mode, len(data), savings)
	}
}
