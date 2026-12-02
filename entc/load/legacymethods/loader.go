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
	// This package and its Ent dependencies sort before schema/field and
	// share its reflect dependency. Go initializes them before schema/field,
	// even when the user's schema package sorts before this package.
	schematype.Generator.Methods = methods
	schematype.Generator.Implements = implements
	if os.Getenv(schematype.LoaderEnv) == "1" {
		// Consume the marker before user schema packages initialize.
		_ = os.Unsetenv(schematype.LoaderEnv)
		schematype.Generator.Record = true
	}
}
