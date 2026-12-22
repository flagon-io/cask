#!/bin/sh
set -eu
# Service implementation packages may depend on their own domain, shared pkg,
# or another domain's explicit contract only. Composition roots are exempt.
imports=$(go list -f '{{.ImportPath}} {{join .Imports " "}}' ./services/...)
printf '%s\n' "$imports" |
awk '
{
 root="github.com/flagon-io/cask/services/"
 own=substr($1,length(root)+1); split(own,a,"/")
 for(i=2;i<=NF;i++) {
  if(index($i,root)!=1)continue
  dep=substr($i,length(root)+1); split(dep,b,"/")
  if((a[1]!=b[1] || a[2]=="contract") && b[2]!="contract") {print "Forbidden domain dependency: " $1 " -> " $i; bad=1}
 }
}
END {exit bad}
'
