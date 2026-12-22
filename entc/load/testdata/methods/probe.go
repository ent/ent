// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package methods

import (
	"database/sql/driver"
	"reflect"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

type Probe struct{ ent.Schema }
type MethodProbe string

func (MethodProbe) Slice([]string)                           {}
func (*MethodProbe) Pointer(*time.Time)                      {}
func (*MethodProbe) Scan(interface{ String() string }) error { return nil }
func (MethodProbe) Value() (driver.Value, error)             { return nil, nil }

var probeField = field.String("probe").GoType(MethodProbe(""))

func init() {
	d := probeField.Descriptor()
	if d.Err != nil || len(d.Info.RType.Methods) != 4 ||
		!d.Info.RType.Implements(reflect.TypeFor[interface{ Slice([]int) }]()) ||
		d.Info.RType.Implements(reflect.TypeFor[interface{ Pointer(*time.Time) }]()) ||
		!d.Info.ValueScanner() {
		panic("loader did not preserve legacy method metadata and matching in package initialization")
	}
}

func (Probe) Fields() []ent.Field { return []ent.Field{probeField} }
