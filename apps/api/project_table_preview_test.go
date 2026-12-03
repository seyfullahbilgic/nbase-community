package main

import ("encoding/json";"testing")
func TestCatalogIdentifier(t *testing.T){
 for _,name:=range []string{"users","_private","table_01"}{if !catalogIdentifier.MatchString(name){t.Errorf("rejected valid name %q",name)}}
 for _,name:=range []string{"","users;DROP TABLE x","a.b","-bad","bad name","üser"}{if catalogIdentifier.MatchString(name){t.Errorf("accepted invalid name %q",name)}}
}
func TestRawJSONPreview(t *testing.T){
 raw:=jsonRaw(`{"id":1,"active":true}`)
 b,err:=json.Marshal(map[string]any{"row":raw})
 if err!=nil||string(b)!=`{"row":{"id":1,"active":true}}`{t.Fatalf("bad preview JSON: %s %v",b,err)}
}
