// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

// Command genfluent runs entc with stock or shared SQL query builders.
package main

import (
	"flag"
	"log"

	"entgo.io/ent/entc"
	"entgo.io/ent/entc/gen"
)

func main() {
	var cfg gen.Config
	flag.StringVar(&cfg.Target, "target", "", "output directory")
	flag.StringVar(&cfg.Package, "package", "", "output import path")
	flag.BoolVar(&cfg.GenericBuilders, "generic-builders", false, "use shared SQL query builders")
	flag.Parse()
	if flag.NArg() != 1 || cfg.Target == "" || cfg.Package == "" {
		log.Fatal("usage: genfluent [-generic-builders] -target <directory> -package <import path> <schema package>")
	}
	if err := entc.Generate(flag.Arg(0), &cfg); err != nil {
		log.Fatal(err)
	}
}
