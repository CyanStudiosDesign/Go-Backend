package db

import "github.com/lib/pq"

func compositeRelationships(table string) ([]Relationship, error) {
	rows, err := db.Query(`SELECT c.conname,s.relname,t.relname,array_agg(a.attname ORDER BY k.ordinality),array_agg(b.attname ORDER BY k.ordinality) FROM pg_constraint c JOIN pg_class s ON s.oid=c.conrelid JOIN pg_namespace sn ON sn.oid=s.relnamespace JOIN pg_class t ON t.oid=c.confrelid JOIN pg_namespace tn ON tn.oid=t.relnamespace CROSS JOIN LATERAL unnest(c.conkey,c.confkey) WITH ORDINALITY k(src,dst,ordinality) JOIN pg_attribute a ON a.attrelid=s.oid AND a.attnum=k.src JOIN pg_attribute b ON b.attrelid=t.oid AND b.attnum=k.dst WHERE c.contype='f' AND cardinality(c.conkey)>1 AND sn.nspname='public' AND tn.nspname='public' AND (s.relname=$1 OR t.relname=$1) GROUP BY c.conname,s.relname,t.relname ORDER BY s.relname,c.conname`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Relationship{}
	for rows.Next() {
		var name, source, target string
		var left, right []string
		if err = rows.Scan(&name, &source, &target, pq.Array(&left), pq.Array(&right)); err != nil {
			return nil, err
		}
		if isInternalTable(source) || isInternalTable(target) {
			continue
		}
		if source == table {
			items = append(items, Relationship{Name: name, Constraint: name, Collection: source, Target: target, Column: left[0], TargetColumn: right[0], Columns: left, TargetColumns: right})
		}
		if target == table {
			items = append(items, Relationship{Name: source + "_" + name, Constraint: name, Collection: target, Target: source, Column: right[0], TargetColumn: left[0], Columns: right, TargetColumns: left, Many: true})
		}
	}
	return items, rows.Err()
}
