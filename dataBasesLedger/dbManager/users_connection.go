package dbmanager

import (
	"database/sql"
	"fmt"
	"sync"

	"github.com/milbertk/class"
	"github.com/milbertk/databasesmng"
)

// Second connection: the usersAK database of usersAppAK, where
// public.companies lives (the company is COPIED from there into invsys).
// Same keys as shao, without prefix: host, port, user, pass, database.
// The security and tracking libraries use these same keys.
var (
	usersDB     *sql.DB
	usersDBOnce sync.Once
	usersDBErr  error
)

// GetUsersDB initializes or returns the connection to the usersAK database.
func GetUsersDB() (*sql.DB, error) {
	usersDBOnce.Do(func() {
		reader, err := class.NewJSONReader("./connection.json")
		if err != nil {
			usersDBErr = fmt.Errorf("failed to read JSON config: %w", err)
			return
		}

		host, ok1 := reader.GetValue("host")
		port, ok2 := reader.GetValue("port")
		user, ok3 := reader.GetValue("user")
		pass, ok4 := reader.GetValue("pass")
		dbname, ok5 := reader.GetValue("database")
		if !(ok1 && ok2 && ok3 && ok4 && ok5) {
			usersDBErr = fmt.Errorf("missing usersAK connection config (host, port, user, pass, database)")
			return
		}

		println("Users DB connection:", host, port, user, dbname)
		conn, err := databasesmng.NewPostgresConnector(host, port, user, pass, dbname)
		if err != nil {
			usersDBErr = fmt.Errorf("failed to connect to the usersAK database: %w", err)
			return
		}
		usersDB = conn.DB
	})
	return usersDB, usersDBErr
}
