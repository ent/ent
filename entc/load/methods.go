// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package load

import (
	// Keep the child program's import in module vendor trees, too.
	_ "entgo.io/ent/entc/load/legacymethods"
	"entgo.io/ent/internal/schematype"
	"entgo.io/ent/schema/field"
)

func fieldInfo(info *field.TypeInfo) *field.TypeInfo {
	return schematype.WithMethods(info).(*field.TypeInfo)
}
