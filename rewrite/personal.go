package main
import("database/sql";"time")
func saveProfile(db *sql.DB,r Request)error{
 p:=r.Item.Profile
 if p.Rating<0||p.Rating>5||p.State!=""&&p.State!="待看"&&p.State!="在看"&&p.State!="已看"{return invalid}
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 if r.Kind=="watch"{p.State="已看";if _,e=tx.Exec("INSERT INTO watched VALUES(?,?)",r.Focus,time.Now().Format(time.RFC3339Nano));e!=nil{return e}}
 res,e:=tx.Exec("INSERT OR REPLACE INTO personal SELECT id,?,?,? FROM items WHERE id=?",p.Rating,p.Favorite,p.State,r.Focus)
 if e!=nil{return e};if n,_:=res.RowsAffected();n!=1{return invalid}
 return tx.Commit()
}
