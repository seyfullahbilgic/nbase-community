package main

import (
 "regexp"
 "testing"
)

func TestProjectIdentifiers(t *testing.T){
 id:="5719961f-16ad-4524-bb9f-6e0c254993a8"
 if !dbNamePattern.MatchString(projectDatabaseName(id)){t.Fatal("invalid database identifier")}
 if !roleNamePattern.MatchString(projectRoleName(id)){t.Fatal("invalid role identifier")}
 if projectDatabaseName(id)==projectRoleName(id){t.Fatal("role and database names must differ")}
 if regexp.MustCompile(`[^a-z0-9_]`).MatchString(projectRoleName(id)){t.Fatal("unsafe identifier")}
}
