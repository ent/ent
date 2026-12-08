// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package legacymethods

import "reflect"

// methods visits the exported methods of the pointer method set.
func methods(t reflect.Type, visit func(string, []reflect.Type, []reflect.Type)) {
	if t.Kind() != reflect.Ptr {
		t = reflect.PtrTo(t)
	}
	for i := 0; i < t.NumMethod(); i++ {
		m := t.Method(i)
		in := make([]reflect.Type, m.Type.NumIn()-1)
		for j := range in {
			in[j] = m.Type.In(j + 1)
		}
		out := make([]reflect.Type, m.Type.NumOut())
		for j := range out {
			out[j] = m.Type.Out(j)
		}
		visit(m.Name, in, out)
	}
}

// implements checks the supplied signature matcher against each method of typ.
func implements(typ reflect.Type, match func(reflect.Method) bool) bool {
	for i := 0; i < typ.NumMethod(); i++ {
		if !match(typ.Method(i)) {
			return false
		}
	}
	return true
}
