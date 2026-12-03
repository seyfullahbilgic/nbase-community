package main

import "testing"

func TestProjectDatabaseName(t *testing.T){
 id:="08b0c9dd-cbdf-409d-9bc5-41b754fac53e"
 got:=projectDatabaseName(id)
 if got!="nbase_p_08b0c9ddcbdf409d9bc541b754fac53e" || !dbNamePattern.MatchString(got){t.Fatalf("unexpected project database name: %q",got)}
}
func TestInvalidProjectIDs(t *testing.T){
 for _,id:=range []string{"", "not-a-uuid", "08b0c9dd-cbdf-409d-9bc5-41b754fac53e/other", "08b0c9ddcbdf409d9bc541b754fac53e"} {
  if uuidPattern.MatchString(id){t.Errorf("accepted invalid UUID %q",id)}
 }
}
