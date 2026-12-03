package storage

import (
	"database/sql"
	"fmt"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
)

const (
	guestRoleID int64 = 1
	userRoleID  int64 = 2
	adminRoleID int64 = 3
)

const usersSchema = `(
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	email TEXT NOT NULL UNIQUE COLLATE NOCASE,
	name TEXT NOT NULL DEFAULT '',
	picture TEXT NOT NULL DEFAULT '',
	role_id INTEGER NOT NULL DEFAULT 1 REFERENCES roles(id) ON DELETE RESTRICT,
	locale TEXT NOT NULL DEFAULT 'id',
	created_at DATETIME NOT NULL DEFAULT (datetime('now')),
	updated_at DATETIME NOT NULL DEFAULT (datetime('now'))
)`

const rolesSchema = `(
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE COLLATE NOCASE,
	description TEXT NOT NULL DEFAULT '',
	is_system INTEGER NOT NULL
)`


func migrateUserRolesTx(tx *sql.Tx) error {
	var legacy, current, locale bool
	if err := tx.QueryRow(`SELECT
		COALESCE(MAX(name = 'role'), 0),
		COALESCE(MAX(name = 'role_id'), 0),
		COALESCE(MAX(name = 'locale'), 0)
		FROM pragma_table_info('users')`).Scan(&legacy, &current, &locale); err != nil {
		return err
	}
	if (legacy || current) && !locale {
		if _, err := tx.Exec(`ALTER TABLE users ADD COLUMN locale TEXT NOT NULL DEFAULT 'id'`); err != nil {
			return err
		}
	}
	if current {
		var autoIncrement bool
		if err := tx.QueryRow(`SELECT instr(upper(sql), 'AUTOINCREMENT') > 0 FROM sqlite_schema WHERE type = 'table' AND name = 'roles'`).Scan(&autoIncrement); err != nil {
			return err
		}
		if autoIncrement {
			return nil
		}
		return migrateRoleIDsTx(tx)
	}
	if _, err := tx.Exec(`CREATE TABLE roles ` + rolesSchema + `;
	CREATE TABLE role_permissions (
		role_id INTEGER NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
		permission TEXT NOT NULL,
		PRIMARY KEY(role_id, permission)
	);`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO roles (id, name, is_system) VALUES (?, ?, 1), (?, ?, 1), (?, ?, 1)`,
		guestRoleID, model.RoleGuest, userRoleID, model.RoleUser, adminRoleID, model.RoleAdmin); err != nil {
		return err
	}
	if legacy {
		if _, err := tx.Exec(`CREATE TABLE users_rbac ` + usersSchema); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO users_rbac (id, email, name, picture, role_id, locale, created_at, updated_at)
			SELECT id, email, name, picture,
			CASE WHEN LOWER(TRIM(role)) IN (?, ?, ?) THEN ? ELSE ? END,
			locale, created_at, updated_at FROM users`,
			model.RoleUser, model.RoleAdmin, model.RoleSuperadmin, userRoleID, guestRoleID); err != nil {
			return fmt.Errorf("copy legacy users: %w", err)
		}
		if _, err := tx.Exec(`DROP TABLE users; ALTER TABLE users_rbac RENAME TO users;`); err != nil {
			return err
		}
	} else if _, err := tx.Exec(`CREATE TABLE users ` + usersSchema); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE INDEX idx_users_email ON users(email);
		CREATE INDEX idx_users_role_id ON users(role_id);`); err != nil {
		return err
	}
	return nil
}

func migrateRoleIDsTx(tx *sql.Tx) error {
	var sequence int64
	var hasSequence bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'sqlite_sequence')`).Scan(&hasSequence); err != nil {
		return err
	}
	if hasSequence {
		if err := tx.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM sqlite_sequence WHERE name = 'roles'`).Scan(&sequence); err != nil {
			return err
		}
	}
	// Renaming the parent first makes the old children reference the old parent.
	// Copy children to shadow tables before dropping them and their parent.
	if _, err := tx.Exec(`ALTER TABLE roles RENAME TO roles_old;
		CREATE TABLE roles ` + rolesSchema + `;
		CREATE TABLE users_rbac ` + usersSchema + `;
		CREATE TABLE role_permissions_rbac (
			role_id INTEGER NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
			permission TEXT NOT NULL,
			PRIMARY KEY(role_id, permission)
		);
		INSERT INTO roles (id, name, description, is_system) SELECT id, name, description, is_system FROM roles_old;
		INSERT INTO users_rbac (id, email, name, picture, role_id, locale, created_at, updated_at)
			SELECT id, email, name, picture, role_id, locale, created_at, updated_at FROM users;
		INSERT INTO role_permissions_rbac (role_id, permission) SELECT role_id, permission FROM role_permissions;
		DROP TABLE users;
		DROP TABLE role_permissions;
		DROP TABLE roles_old;
		ALTER TABLE users_rbac RENAME TO users;
		ALTER TABLE role_permissions_rbac RENAME TO role_permissions;
		CREATE INDEX idx_users_email ON users(email);
		CREATE INDEX idx_users_role_id ON users(role_id);`); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE sqlite_sequence SET seq = MAX(seq, ?) WHERE name = 'roles'`, sequence); err != nil {
		return err
	}
	for _, table := range []string{"users", "role_permissions"} {
		rows, err := tx.Query(`PRAGMA foreign_key_check(` + table + `)`)
		if err != nil {
			return err
		}
		invalid := rows.Next()
		iterationErr := rows.Err()
		closeErr := rows.Close()
		if iterationErr != nil {
			return iterationErr
		}
		if closeErr != nil {
			return closeErr
		}
		if invalid {
			return fmt.Errorf("foreign key check failed for %s", table)
		}
	}
	return nil
}
