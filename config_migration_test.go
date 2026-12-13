package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenStoreAddsFakeFeedToExistingConfig(t *testing.T) {
	dir := t.TempDir()
	legacy := defaults()
	filtered := legacy.Lists[:0]
	for _, feed := range legacy.Lists {
		if feed.URL != fakeFeedURL {
			filtered = append(filtered, feed)
		}
	}
	legacy.Lists = filtered
	if err := saveJSON(filepath.Join(dir, "config.json"), legacy); err != nil {
		t.Fatal(err)
	}
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, feed := range store.cur.Load().Lists {
		if feed.URL == fakeFeedURL {
			found = true
			if !feed.Enabled || feed.Kind != "security" || feed.Name != fakeFeedName {
				t.Fatalf("unexpected HaGeZi feed config: %#v", feed)
			}
		}
	}
	if !found {
		t.Fatal("upgrade did not add the HaGeZi Fake feed")
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var persisted Config
	if err = json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	for _, feed := range persisted.Lists {
		if feed.URL == fakeFeedURL {
			return
		}
	}
	t.Fatal("new default feed was not persisted")
}
