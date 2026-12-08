// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package schematype

import "reflect"

// LoaderEnv is the private process marker passed to the temporary loader.
const LoaderEnv = "_ENTC_SCHEMA_LOADER"

// WithMethods copies a field type descriptor for serialization by entc/load.
// The field package supplies the callback to keep the live type private.
var WithMethods func(any) any

// Generator is set during initialization by the loader or generator.
// Ordinary application binaries do not link the implementations.
var Generator struct {
	Record     bool
	Methods    func(reflect.Type, func(string, []reflect.Type, []reflect.Type))
	Implements func(reflect.Type, func(reflect.Method) bool) bool
}
