package api

import "testing"

func TestJianweiLibraryOrderPreservesIDsAndUnknownLibraries(t *testing.T) {
	rows := []any{map[string]any{"Name": "Custom", "Id": "90"}, map[string]any{"Name": "韩剧", "Id": "32"}, map[string]any{"Name": "国漫", "Id": "40"}, map[string]any{"Name": "华语电影", "Id": "3"}}
	orderMediaLibraries(map[string]any{"Items": rows})
	for i, id := range []string{"3", "40", "32", "90"} {
		if asString(rows[i].(map[string]any)["Id"]) != id {
			t.Fatal("wrong order or altered native IDs", rows)
		}
	}
}
