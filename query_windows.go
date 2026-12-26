package main

import (
 "strconv"
 "strings"
)

// Relation children share a single edge and a single target, so two different
// credits can never satisfy separate clauses of one role predicate.
type Condition struct{
 Kind,Mode,Tag,Property,Value,Upper,Role string
 Not,Reverse bool
 Children []Condition
}
type queryPlan struct{args []any; nodes int}
func (q *queryPlan) arg(v any)string{q.args=append(q.args,v);return "?"}
func (q *queryPlan) build(c Condition,item,edge string,depth int)(string,error){
 q.nodes++
 if q.nodes>40||depth>5||len(c.Value)>2048||len(c.Property)>160{return "",invalid}
 seq:=strconv.Itoa(q.nodes)
 var expr string
 if c.Kind!="group"&&c.Kind!="link"&&len(c.Children)!=0{return "",invalid}
 switch c.Kind{
 case "group","link":
  if c.Mode!="all"&&c.Mode!="any"{return "",invalid}
  child,credit:=item,edge
  if c.Kind=="link"{
   child="t"+seq;credit="l"+seq
   src,dst:="item","target";if c.Reverse{src,dst=dst,src}
   expr="EXISTS(SELECT 1 FROM links "+credit+" JOIN items "+child+" ON "+child+".id="+credit+"."+dst+" WHERE "+credit+"."+src+"="+item+".id AND "+child+".id NOT IN(SELECT item FROM trash)"
   if c.Role!=""{expr+=" AND "+credit+".role="+q.arg(c.Role)}
  }else if len(c.Children)==0{return "",invalid}
  parts:=[]string{}
  for _,x:=range c.Children{
   clause,e:=q.build(x,child,credit,depth+1);if e!=nil{return "",e}
   parts=append(parts,clause)
  }
  join:=" AND ";if c.Mode=="any"{join=" OR "}
  bundle:="("+strings.Join(parts,join)+")"
  if c.Kind=="group"{expr=bundle}else{
   if len(parts)>0{expr+=" AND "+bundle};expr+=")"
  }
 case "tag":
  if !validPath(c.Tag){return "",invalid}
  expr="EXISTS(SELECT 1 FROM membership WHERE item="+item+".id AND path="+q.arg(c.Tag)+")"
 case "title":
  if c.Value==""{return "",invalid}
  expr="instr(lower("+item+".title),lower("+q.arg(c.Value)+"))>0"
 case "field","edge":
  if c.Property==""{return "",invalid}
  table,where:="searchable_fields","item="+item+".id"
  if c.Kind=="edge"{
   if edge==""{return "",invalid}
   table="edge_values";where="edge="+edge+".id"
  }
  expr="EXISTS(SELECT 1 FROM "+table+" WHERE "+where+" AND name="+q.arg(c.Property)
  switch c.Mode{
  case "has":
  case "eq":expr+=" AND value="+q.arg(c.Value)+" COLLATE NOCASE"
  case "contains":expr+=" AND instr(lower(value),lower("+q.arg(c.Value)+"))>0"
  case "range":
   if c.Value==""&&c.Upper==""{return "",invalid}
   expr+=" AND kind='数字'"
   var from float64
   for n,v:=range []string{c.Value,c.Upper}{
    if v==""{continue};if !validValue("数字","",v){return "",invalid}
    x,_:=strconv.ParseFloat(v,64)
    op:=">="
    if n==0{from=x}else{op="<=";if c.Value!=""&&x<from{return "",invalid}}
    expr+=" AND CAST(value AS REAL)"+op+q.arg(x)
   }
  default:return "",invalid
  }
  expr+=")"
 default:return "",invalid
 }
 if c.Not{expr="NOT ("+expr+")"}
 return expr,nil
}
