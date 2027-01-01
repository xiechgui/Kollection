package main

import (
    "database/sql"
    "strings"

    "github.com/xiechgui/Kollection/internal/catalog"
)

func schema(db *sql.DB)error{
    _,err:=db.Exec(catalog.DDL+"\n"+pluginDDL+"\n"+profilesDDL+"\n"+taskDDL+"\n"+workflowDDL+"\n"+resourceDDL)
    return err
}

// Only called with exclusive access to both files. The destination is new.
func transferLibrary(src,dst *sql.DB)error{
    from,err:=src.Begin()
    if err!=nil{return err}
    defer from.Rollback()
    var result string
    if e:=from.QueryRow("PRAGMA integrity_check").Scan(&result);e!=nil||result!="ok"{return invalid}
    tx,err:=dst.Begin()
    if err!=nil{return err}
    defer tx.Rollback()
    if _,err=tx.Exec("PRAGMA defer_foreign_keys=ON; DELETE FROM catalog");err!=nil{return err}
    for _,name:=range []string{"catalog","tags","properties","items","item_tags","entries","installed_plugins","plugin_mappings","plugin_profiles","workflows","tasks","resources","field_options","previews","preferences","search_exclusions"}{
        if err=copyTable(from,tx,name);err!=nil{return err}
    }
    return tx.Commit()
}

func copyTable(from,to *sql.Tx,name string)error{
    rows,err:=from.Query("SELECT * FROM "+name+" ORDER BY rowid")
    if err!=nil{return err}
    defer rows.Close()
    cols,err:=rows.Columns()
    if err!=nil{return err}
    stmt,err:=to.Prepare("INSERT INTO "+name+" VALUES(?"+strings.Repeat(",?",len(cols)-1)+")")
    if err!=nil{return err}
    defer stmt.Close()
    values:=make([]any,len(cols))
    args:=make([]any,len(cols))
    for i:=range values{args[i]=&values[i]}
    for rows.Next(){
        if err=rows.Scan(args...);err!=nil{return err}
        if _,err=stmt.Exec(values...);err!=nil{return err}
    }
    return rows.Err()
}
