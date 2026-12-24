package components

import "encoding/hex"

// domID is the id of one repeated element or editor of a bots screen. It carries the item's key, hex-encoded, so any key
// (a host typed by the user, a name with spaces) gives a valid id that no other item shares. The same item has the same id
// on every render, so a morph matches its element to itself and never to the element of another item. The empty key is the
// item being created.
func domID(prefix string, key string) string {
	if key == "" {
		return prefix + "-new"
	}
	return prefix + "-" + hex.EncodeToString([]byte(key))
}
