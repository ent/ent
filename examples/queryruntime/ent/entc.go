// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

//go:build ignore

package main

import (
	"log"

	"entgo.io/ent/entc"
	"entgo.io/ent/entc/gen"
)

func main() {
	if err := entc.Generate("./schema", &gen.Config{
		GenericBuilders: true,
		Features: []gen.Feature{
			gen.FeaturePrivacy, gen.FeatureSnapshot, gen.FeatureEntQL, gen.FeatureUpsert,
			gen.FeatureExecQuery, gen.FeatureLock, gen.FeatureIntercept, gen.FeatureModifier,
		},
	}); err != nil {
		log.Fatal(err)
	}
}
