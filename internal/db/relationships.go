package db

import "fmt"

type Relationship struct {
	Columns       []string `json:"columns,omitempty"`
	TargetColumns []string `json:"target_columns,omitempty"`
	Through       string   `json:"through,omitempty"`
	ThroughSource string   `json:"through_source,omitempty"`
	ThroughTarget string   `json:"through_target,omitempty"`
	Name          string   `json:"name"`
	Constraint    string   `json:"constraint"`
	Collection    string   `json:"collection"`
	Column        string   `json:"column"`
	Target        string   `json:"target"`
	TargetColumn  string   `json:"target_column"`
	Many          bool     `json:"many"`
}

// Single-column foreign keys expose forward and reverse relationship names.
func Relationships(table string) ([]Relationship, error) {
	if err := writableTable(table); err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT c.conname,src.relname,a.attname,dst.relname,b.attname
 FROM pg_constraint c JOIN pg_class src ON src.oid=c.conrelid JOIN pg_namespace ns ON ns.oid=src.relnamespace
 JOIN pg_class dst ON dst.oid=c.confrelid JOIN pg_namespace nd ON nd.oid=dst.relnamespace
 JOIN pg_attribute a ON a.attrelid=src.oid AND a.attnum=c.conkey[1]
 JOIN pg_attribute b ON b.attrelid=dst.oid AND b.attnum=c.confkey[1]
 WHERE c.contype='f' AND ns.nspname='public' AND nd.nspname='public' AND array_length(c.conkey,1)=1
 AND (src.relname=$1 OR dst.relname=$1) ORDER BY src.relname,c.conname`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Relationship{}
	seen := map[string]bool{}
	for rows.Next() {
		var c, src, column, dst, target string
		if err = rows.Scan(&c, &src, &column, &dst, &target); err != nil {
			return nil, err
		}
		if isInternalTable(src) || isInternalTable(dst) {
			continue
		}
		add := func(r Relationship) error {
			if seen[r.Name] {
				return fmt.Errorf("%w: ambiguous relationship name %s", ErrInvalid, r.Name)
			}
			seen[r.Name] = true
			items = append(items, r)
			return nil
		}
		if src == table {
			if err = add(Relationship{Name: column, Constraint: c, Collection: src, Column: column, Target: dst, TargetColumn: target, Many: false}); err != nil {
				return nil, err
			}
		}
		if dst == table {
			if err = add(Relationship{Name: src + "_" + column, Constraint: c, Collection: dst, Column: target, Target: src, TargetColumn: column, Many: true}); err != nil {
				return nil, err
			}
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	extra, err := junctionRelationships(table)
	if err != nil {
		return nil, err
	}
	composite, err := compositeRelationships(table)
	if err != nil {
		return nil, err
	}
	extra = append(extra, composite...)
	for _, rel := range extra {
		if seen[rel.Name] {
			return nil, fmt.Errorf("%w: ambiguous relationship %s", ErrInvalid, rel.Name)
		}
		seen[rel.Name] = true
		items = append(items, rel)
	}
	return items, nil
}
