package db

import (
	"fmt"
	"strings"
)

type Junction struct {
	Name        string `json:"name"`
	Left        string `json:"left"`
	Right       string `json:"right"`
	LeftColumn  string `json:"left_column"`
	RightColumn string `json:"right_column"`
}

func CreateJunction(v Junction) error {
	for _, s := range []string{v.Name, v.Left, v.Right} {
		if err := writableTable(s); err != nil {
			return err
		}
	}
	if v.LeftColumn == "" {
		v.LeftColumn = v.Left + "_id"
	}
	if v.RightColumn == "" {
		v.RightColumn = v.Right + "_id"
	}
	for _, s := range []string{v.LeftColumn, v.RightColumn} {
		if err := validateIdentifier(s); err != nil {
			return err
		}
	}
	if v.LeftColumn == v.RightColumn || v.LeftColumn == "id" || v.RightColumn == "id" {
		return ErrInvalid
	}
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	kinds := []string{}
	for _, table := range []string{v.Left, v.Right} {
		var kind string
		err = tx.QueryRow(`SELECT data_type FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name='id'`, table).Scan(&kind)
		if err != nil {
			return err
		}
		switch kind {
		case "smallint", "integer", "bigint":
		default:
			return fmt.Errorf("%w: junction helpers require integer-ID API collections", ErrInvalid)
		}
		kinds = append(kinds, kind)
	}
	query := "CREATE TABLE " + tableSQL(v.Name) + " (id SERIAL PRIMARY KEY," + quote(v.LeftColumn) + " " + kinds[0] + " NOT NULL REFERENCES " + tableSQL(v.Left) + "(id) ON DELETE CASCADE," + quote(v.RightColumn) + " " + kinds[1] + " NOT NULL REFERENCES " + tableSQL(v.Right) + "(id) ON DELETE CASCADE, UNIQUE (" + quote(v.LeftColumn) + "," + quote(v.RightColumn) + "))"
	if _, err = tx.Exec(query); err != nil {
		return err
	}
	if _, err = tx.Exec("CREATE INDEX ON " + tableSQL(v.Name) + " (" + quote(v.RightColumn) + ")"); err != nil {
		return err
	}
	if err = AttachAudit(tx, v.Name); err != nil {
		return err
	}
	return tx.Commit()
}
func junctionRelationships(table string) ([]Relationship, error) {
	rows, err := db.Query(`SELECT j.relname,a.attname,b.attname,t.relname,at.attname,bt.attname
 FROM pg_constraint f JOIN pg_constraint g ON f.conrelid=g.conrelid AND f.oid<>g.oid
 JOIN pg_class j ON j.oid=f.conrelid JOIN pg_namespace n ON n.oid=j.relnamespace
 JOIN pg_class source ON source.oid=f.confrelid JOIN pg_namespace sn ON sn.oid=source.relnamespace
 JOIN pg_class t ON t.oid=g.confrelid JOIN pg_namespace tn ON tn.oid=t.relnamespace
 JOIN pg_attribute a ON a.attrelid=j.oid AND a.attnum=f.conkey[1]
 JOIN pg_attribute b ON b.attrelid=j.oid AND b.attnum=g.conkey[1]
 JOIN pg_attribute at ON at.attrelid=source.oid AND at.attnum=f.confkey[1]
 JOIN pg_attribute bt ON bt.attrelid=t.oid AND bt.attnum=g.confkey[1]
 WHERE f.contype='f' AND g.contype='f' AND n.nspname='public' AND sn.nspname='public' AND tn.nspname='public' AND source.relname=$1
 AND cardinality(f.conkey)=1 AND cardinality(g.conkey)=1 AND f.conkey[1]<>g.conkey[1]
 AND EXISTS(SELECT 1 FROM pg_constraint u WHERE u.conrelid=j.oid AND u.contype IN ('u','p') AND cardinality(u.conkey)=2 AND u.conkey @> ARRAY[f.conkey[1],g.conkey[1]]::smallint[])
 ORDER BY j.relname,a.attname,b.attname`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Relationship{}
	for rows.Next() {
		var junction, left, right, target, sourceKey, targetKey string
		if err = rows.Scan(&junction, &left, &right, &target, &sourceKey, &targetKey); err != nil {
			return nil, err
		}
		if isInternalTable(junction) || isInternalTable(target) {
			continue
		}
		items = append(items, Relationship{Name: strings.Join([]string{junction, right, "via", left}, "_"), Collection: table, Column: sourceKey, Target: target, TargetColumn: targetKey, Many: true, Through: junction, ThroughSource: left, ThroughTarget: right})
	}
	return items, rows.Err()
}
