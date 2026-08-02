// Package infra implements app's remaining ports. historystore.go: the
// local session-history cache, SQLite via modernc.org/sqlite (pure-Go,
// no cgo — must run identically on desktop and embedded via gomobile
// bind on Android). See model.md's resolved open question.
package infra
