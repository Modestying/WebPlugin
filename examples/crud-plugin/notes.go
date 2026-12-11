package main

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
)

const (
	maxTitleLength = 120
	maxBodyLength  = 2000
)

type note struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

type noteStore interface {
	List(context.Context) ([]note, error)
	Create(context.Context, string, string) (note, error)
	Update(context.Context, int64, string, string) (note, bool, error)
	Delete(context.Context, int64) (bool, error)
}

func validateNote(title, body string) (string, string, error) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > maxTitleLength || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return "", "", errors.New("标题需为 1–120 个字符，且不能包含控制字符")
	}
	if utf8.RuneCountInString(body) > maxBodyLength || strings.IndexFunc(body, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\t'
	}) >= 0 {
		return "", "", errors.New("内容最多 2000 个字符，只能包含普通文本、换行和制表符")
	}
	return title, body, nil
}

type mysqlNotes struct {
	db       *sql.DB
	mu       sync.Mutex
	migrated bool
}

func newMySQLNotes(config *mysql.Config) (*mysqlNotes, error) {
	connector, err := mysql.NewConnector(config)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(1)
	return &mysqlNotes{db: db}, nil
}

func (s *mysqlNotes) Close() error { return s.db.Close() }

func (s *mysqlNotes) ready(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.migrated {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS notes (
		id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
		title VARCHAR(120) NOT NULL,
		body VARCHAR(2000) NOT NULL
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
	if err != nil {
		return err
	}
	s.migrated = true
	return nil
}

func (s *mysqlNotes) List(ctx context.Context) ([]note, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, title, body FROM notes ORDER BY id DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notes := make([]note, 0)
	for rows.Next() {
		var item note
		if err := rows.Scan(&item.ID, &item.Title, &item.Body); err != nil {
			return nil, err
		}
		notes = append(notes, item)
	}
	return notes, rows.Err()
}

func (s *mysqlNotes) Create(ctx context.Context, title, body string) (note, error) {
	if err := s.ready(ctx); err != nil {
		return note{}, err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO notes (title, body) VALUES (?, ?)`, title, body)
	if err != nil {
		return note{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return note{}, err
	}
	return note{ID: id, Title: title, Body: body}, nil
}

func (s *mysqlNotes) Update(ctx context.Context, id int64, title, body string) (note, bool, error) {
	if err := s.ready(ctx); err != nil {
		return note{}, false, err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE notes SET title = ?, body = ? WHERE id = ?`, title, body, id)
	if err != nil {
		return note{}, false, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return note{}, false, err
	}
	if changed == 0 {
		return note{}, false, nil
	}
	return note{ID: id, Title: title, Body: body}, true, nil
}

func (s *mysqlNotes) Delete(ctx context.Context, id int64) (bool, error) {
	if err := s.ready(ctx); err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM notes WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed > 0, err
}
