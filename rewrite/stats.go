package main
import "database/sql"
type Drive struct{Letter string;Files,Bytes,Unavailable int64}
type Overview struct{Items,Movies,Files,Bytes,Rated,Watched int64; Drives []Drive}
func overview(db *sql.DB)(Overview,error){
 var o Overview
 e:=db.QueryRow(`SELECT (SELECT count(*) FROM items),(SELECT count(DISTINCT item) FROM videos),(SELECT count(*) FROM fields WHERE name='个人评分'),(SELECT count(*) FROM fields WHERE name='观看记录')`).Scan(&o.Items,&o.Movies,&o.Rated,&o.Watched)
 if e!=nil{return o,e}
 rows,e:=db.Query(`SELECT upper(substr(v.path,1,2)),count(*),sum(v.bytes),sum(CASE WHEN r.offline OR v.missing THEN 1 ELSE 0 END) FROM videos v JOIN roots r ON v.root=r.path GROUP BY 1 ORDER BY 3 DESC`)
 if e!=nil{return o,e};defer rows.Close()
 for rows.Next(){var d Drive;if e=rows.Scan(&d.Letter,&d.Files,&d.Bytes,&d.Unavailable);e!=nil{return o,e};o.Files+=d.Files;o.Bytes+=d.Bytes;o.Drives=append(o.Drives,d)}
 return o,rows.Err()
}
