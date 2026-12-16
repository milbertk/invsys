package dbmanager

import (
	"database/sql"
	"fmt"
	"sync"

	"github.com/milbertk/class"
	"github.com/milbertk/databasesmng"
)

var (
	db    *sql.DB
	once  sync.Once
	dbErr error
)

// GetPostgresDB initializes or returns the connection to the invsys database
// (same pattern as shao). It reads the keys with the "invsys" prefix from
// connection.json: invsyshost, invsysport, invsysuser, invsyspass,
// invsysdatabase. The password is never printed.
func GetPostgresDB() (*sql.DB, error) {
	once.Do(func() {
		reader, err := class.NewJSONReader("./connection.json")
		if err != nil {
			dbErr = fmt.Errorf("failed to read JSON config: %w", err)
			return
		}

		host, ok1 := reader.GetValue("invsyshost")
		port, ok2 := reader.GetValue("invsysport")
		user, ok3 := reader.GetValue("invsysuser")
		pass, ok4 := reader.GetValue("invsyspass")
		dbname, ok5 := reader.GetValue("invsysdatabase")
		if !(ok1 && ok2 && ok3 && ok4 && ok5) {
			dbErr = fmt.Errorf("missing invsys connection config (invsyshost, invsysport, invsysuser, invsyspass, invsysdatabase)")
			return
		}

		println("invsys DB connection:", host, port, user, dbname)
		conn, err := databasesmng.NewPostgresConnector(host, port, user, pass, dbname)
		if err != nil {
			dbErr = fmt.Errorf("failed to connect to the invsys database: %w", err)
			return
		}
		db = conn.DB
	})
	return db, dbErr
}
