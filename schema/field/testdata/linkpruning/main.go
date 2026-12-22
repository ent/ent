// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package main

import (
	"reflect"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"

	"github.com/google/uuid"
)

type linkCanary struct{}
type label string

func (*linkCanary) Used()            { println("used") }
func (*linkCanary) UnusedLinkProbe() { println("unused") }

var schemaFields = []ent.Field{
	field.UUID("id", uuid.UUID{}),
	field.JSON("payload", map[string]string{}),
	field.String("label").GoType(label("")),
}
var methodTarget = []interface{ Used() }{&linkCanary{}}
var types = []reflect.Type{reflect.TypeFor[int](), reflect.TypeFor[any]()}

func main() {
	for _, f := range schemaFields {
		println(f.Descriptor().Name)
	}
	methodTarget[0].Used()
	println(types[0].Implements(types[1]))
}
