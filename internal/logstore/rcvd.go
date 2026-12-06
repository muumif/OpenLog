package logstore

import (
	"database/sql"
	"fmt"
	"strings"
)

// The log format keeps the received report and the received exchange in
// one column, qsodata.rcvd: the report padded to three characters, a
// space, then the exchange ("599 004", "59  59"). The report is the first
// three characters and the exchange starts at the fifth.

// splitRcvd splits a stored rcvd value into report and exchange.
func splitRcvd(s string) (rst, exch string) {
	rst = strings.TrimSpace(s[:min(3, len(s))])
	if len(s) > 4 {
		exch = s[4:]
	}
	return rst, exch
}

// joinRcvd is the inverse of splitRcvd. A report longer than three
// characters does not fit the column layout and is cut.
func joinRcvd(rst, exch string) string {
	return fmt.Sprintf("%-3s %s", rst[:min(3, len(rst))], exch)
}

// phoneRST is the default report for a mode: 59 for phone, 599 otherwise.
func phoneRST(mode string) string {
	switch m := strings.ToUpper(mode); {
	case strings.HasSuffix(m, "SB"), m == "AM", m == "FM":
		return "59"
	}
	return "599"
}

// migrateRSTRcvd converts logs written by earlier OpenLog versions, which
// kept only the exchange in rcvd and the report in an added rstrcvd
// column, to the shared layout and drops that column. Rows already in
// that layout (an empty rstrcvd and a space after the report) are
// left as they are.
func (s *Store) migrateRSTRcvd() error {
	var n int
	if err := s.db.QueryRow("select count(*) from pragma_table_info('qsodata') where name='rstrcvd'").Scan(&n); err != nil || n == 0 {
		return err
	}
	return s.tx(func(tx *sql.Tx) error {
		rows, err := tx.Query("select idqso, mode, rcvd, rstrcvd from qsodata")
		if err != nil {
			return err
		}
		type fix struct {
			id   int
			rcvd string
		}
		var fixes []fix
		for rows.Next() {
			var (
				id                  int
				mode, rcvd, rstRcvd sql.NullString
			)
			if err := rows.Scan(&id, &mode, &rcvd, &rstRcvd); err != nil {
				rows.Close()
				return err
			}
			r := rcvd.String
			if rstRcvd.String == "" && len(r) >= 4 && r[3] == ' ' {
				continue // already in the shared layout
			}
			rst := rstRcvd.String
			if rst == "" {
				rst = phoneRST(mode.String)
			}
			fixes = append(fixes, fix{id, joinRcvd(rst, r)})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, f := range fixes {
			if _, err := tx.Exec("update qsodata set rcvd=? where idqso=?", f.rcvd, f.id); err != nil {
				return err
			}
		}
		_, err = tx.Exec("alter table qsodata drop column rstrcvd")
		return err
	})
}
