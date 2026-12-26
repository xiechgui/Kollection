// SQLCipher connector and isolated storage self-test.
package main

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"

	"context"
	"database/sql/driver"
	"github.com/mattn/go-sqlite3"
)

const marker = "privateIndexCanary9463"

type connector struct { path, key string }
func (c connector) Driver() driver.Driver {
    return &sqlite3.SQLiteDriver{ConnectHook: func(db *sqlite3.SQLiteConn) error {
        if c.key == "" {return configure(db)}
        _,err:=db.Exec("PRAGMA key = '"+hex.EncodeToString([]byte(c.key))+"'",nil)
        if err!=nil{return err}
        return configure(db)
    }}
}
func configure(db *sqlite3.SQLiteConn)error{
    _,err:=db.Exec("PRAGMA foreign_keys=ON; PRAGMA busy_timeout=3000",nil)
    return err
}
func (c connector) Connect(ctx context.Context)(driver.Conn,error){return c.Driver().Open(c.path)}

func open(path,key string)(*sql.DB,error){
    db:=sql.OpenDB(connector{path,key})
    var err error
    db.SetMaxOpenConns(1)
	var count int
	if err = db.QueryRow("SELECT count(*) FROM sqlite_master").Scan(&count); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func populate(key string) error {
	db, err := open("probe.db", key)
	if err != nil { return err }
	defer db.Close()
	var cipher, sqlite string
	if err = db.QueryRow("PRAGMA cipher_version").Scan(&cipher); err != nil || cipher == "" {
		return errors.New("SQLCipher unavailable")
	}
	if err = db.QueryRow("SELECT sqlite_version()").Scan(&sqlite); err != nil { return err }
	fmt.Println("SQLCipher", cipher, "SQLite", sqlite)
	for _, stmt := range []string{
		"PRAGMA temp_store=MEMORY",
		"CREATE TABLE items(id INTEGER PRIMARY KEY, code TEXT UNIQUE, name TEXT NOT NULL)",
		"CREATE VIRTUAL TABLE search USING fts5(code,name)",
		"CREATE TRIGGER added AFTER INSERT ON items BEGIN INSERT INTO search(rowid,code,name) VALUES(new.id,new.code,new.name); END",
	} {
		if _, err = db.Exec(stmt); err != nil { return err }
	}
	_, err = db.Exec("INSERT INTO items(code,name) VALUES(?,?)", "demo013", marker+" 测试資料 サンプル")
	return err
}

func probe() error {
	cwd, err := os.Getwd()
	if err != nil { return err }
	dir, err := os.MkdirTemp("", "kollection-probe-")
	if err != nil { return err }
	defer os.RemoveAll(dir)
	if err = os.Chdir(dir); err != nil { return err }
	defer os.Chdir(cwd)
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil { return err }
	key := hex.EncodeToString(secret[:])
	if err = populate(key); err != nil { return err }
	data, err := os.ReadFile("probe.db")
	if err != nil { return err }
	if len(data)<512 || bytes.HasPrefix(data, []byte("SQLite format 3")) || bytes.Contains(data, []byte(marker)) {
		return errors.New("unexpected file content")
	}
	for _, candidate := range []string{"", "invalid"} {
		if db, e := open("probe.db", candidate); e == nil {
			db.Close()
			return errors.New("unauthorized schema read")
		}
	}
	fmt.Println("PASS header, marker, no key and wrong key")
	db, err := open("probe.db", key)
	if err != nil { return err }
	defer db.Close()
	for _, term := range []string{"demo013", "测试資料", "サンプル", marker} {
		var id int
		if err = db.QueryRow("SELECT rowid FROM search WHERE search MATCH ?", term).Scan(&id); err != nil { return err }
		if id != 1 { return errors.New("invalid search hit") }
	}
	fmt.Println("PASS reopen and FTS5 exact tokens")
	return nil
}

func selfTest() {
	if err := probe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
