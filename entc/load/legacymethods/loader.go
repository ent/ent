// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

// Package legacymethods initializes method recording in the temporary schema
// loader. It is imported by a main package in the schema's module, so its
// import path cannot be internal. It is not intended for direct use.
package legacymethods

import (
	"os"

	"entgo.io/ent/internal/schematype"
)

func init() {
	// Go initializes ready packages in import-path order. All dependencies
	// of this package (reflect, os and internal/schematype) are also
	// dependencies of schema/field, which reaches os through fmt. This package
	// sorts before schema/field, so it initializes before any schema that
	// depends on schema/field, even if that schema sorts first.
	schematype.Generator.Methods = methods
	schematype.Generator.Implements = implements
	if os.Getenv(schematype.LoaderEnv) == "1" {
		// Consume the marker before user schema packages initialize.
		_ = os.Unsetenv(schematype.LoaderEnv)
		schematype.Generator.Record = true
	}
}
