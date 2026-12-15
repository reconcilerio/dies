/*
Copyright 2026 the original author or authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package orders_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	orders "reconciler.io/dies/tutorials/lessons/19-logic"
)

func TestLogic(t *testing.T) {
	ctx := context.Background()
	// order returns an order of items, each of a quantity, in order
	order := func(t *testing.T, items ...any) *orders.OrderDie {
		stamped, err := orders.OrderBlank.DieStamp(func(m *orders.OrderDieMut) error {
			if err := errors.Join(m.Metadata().Namespace().Set("default"), m.Metadata().Name().Set("table-4")); err != nil {
				return err
			}
			for i := 0; i < len(items); i += 2 {
				if err := m.Spec().Items().At(items[i].(string)).Quantity().Set(int32(items[i+1].(int))); err != nil {
					return err
				}
			}
			return nil
		})
		dietesting.NoError(t, err)
		return stamped

	}
	quantities := func(d *orders.OrderDie) map[string]int32 {
		q := map[string]int32{}
		for name, item := range d.Spec().Items().All() {
			q[name] = item.Quantity().Get()
		}
		return q
	}

	t.Run("task 1: defaulting", func(t *testing.T) {
		m := order(t, "soup", 0, "bread", 2).DieMutable()
		err := check.Do(t, func() error { return die.Default(ctx, m) })
		check.NoError(t, "Defaulting an order should succeed.", err)
		got := quantities(m.DieImmutable())
		check.Todo(t, 1, got["soup"] != 0)
		check.DeepEqual(t, "Defaulting should order 1 soup, and keep 2 bread.", got, map[string]int32{"soup": 1, "bread": 2},
			"set the quantity to 1 only when it's 0: die.Default calls each item's DieDefault, wherever it is.")

		failing := check.FailingMut(t, order(t, "soup", 0).DieMutable())
		err = check.Do(t, func() error { return die.Default(ctx, failing) })
		check.Propagated(t, "When its write fails, DieDefault should return the error.", err,
			"return the error the quantity's Set returns.")
	})

	t.Run("task 2: validating", func(t *testing.T) {
		errs, err := check.Call2(t, func() (field.ErrorList, error) {
			return die.ValidateCreate(ctx, order(t, "soup", 1, "bread", 12))
		})
		check.NoError(t, "Validating an order should succeed.", err)
		check.Todo(t, 2, len(errs) > 0)
		check.Equal(t, "An order of 12 bread should have one error.", len(errs), 1, fmt.Sprint(errs))
		check.Equal(t, "Its error should be at the bread's quantity, the second item's.", errs[0].Field, "spec.items[1].quantity",
			"validation.Invalid(d.Quantity(), \"…\") locates the error at the item's quantity, from the root: a die knows where it is.")
		errs, _ = die.ValidateCreate(ctx, order(t, "bread", 10))
		check.Equal(t, "An order of 10 bread should be valid.", len(errs), 0, fmt.Sprint(errs))
	})

	t.Run("task 3: validating an update", func(t *testing.T) {
		old := order(t, "soup", 1, "bread", 3)
		errs, err := check.Call2(t, func() (field.ErrorList, error) {
			return die.ValidateUpdate(ctx, order(t, "bread", 2, "soup", 1), old)
		})
		check.NoError(t, "Validating an update should succeed.", err)
		check.Todo(t, 3, len(errs) > 0)
		check.Equal(t, "An update from 3 bread to 2 should have one error.", len(errs), 1, fmt.Sprint(errs))
		check.Equal(t, "Its error should be at the bread's quantity, now the first item's.", errs[0].Field, "spec.items[0].quantity",
			"die.OldOf(d, op) returns the old item of the same name, wherever it was: compare their quantities.")
		check.Equal(t, "It should be forbidden.", errs[0].Type, field.ErrorTypeForbidden, "validation.Forbidden(d.Quantity(), \"…\")")
		errs, _ = die.ValidateUpdate(ctx, order(t, "soup", 2, "bread", 3), old)
		check.Equal(t, "An update to more soup should be valid.", len(errs), 0, fmt.Sprint(errs))
		errs, _ = die.ValidateCreate(ctx, order(t, "bread", 2))
		check.Equal(t, "A new order has no old one, so 2 bread should be valid.", len(errs), 0, fmt.Sprint(errs),
			"in a create, die.OldOf returns false.")
	})

	t.Run("task 4: a server that defaults", func(t *testing.T) {
		c := check.Call(t, func() *fake.Client { return orders.Kitchen() })
		check.Todo(t, 4, c != nil)
		ordered := client.For[*orders.OrderDie](c)
		created, err := ordered.Create(ctx, order(t, "soup", 0))
		check.NoError(t, "Creating an order should succeed.", err)
		check.Equal(t, "The server should default the soup's quantity to 1.", created.Spec().Items().At("soup").Quantity().Get(), int32(1),
			"fake.WithDefaulting(SchemeGroupVersion.WithKind(\"Order\")) turns defaulting on for orders.")
		_, err = ordered.Create(ctx, order(t, "bread", 12))
		check.True(t, "The server should refuse an order of 12 bread as invalid.", apierrors.IsInvalid(err),
			"the fake validates by your dies, unless told not to.")
	})

	t.Run("task 5: a waiter's app", func(t *testing.T) {
		kitchen := func(t *testing.T) *fake.Client {
			c := orders.Kitchen()
			if c == nil {
				check.True(t, "Kitchen should return a server, to serve orders.", false,
					"this task's tests run against Kitchen, of task 4: do it first.")
				t.FailNow()
			}
			_, err := client.For[*orders.OrderDie](c).Create(ctx, order(t, "bread", 3))
			dietesting.NoError(t, err)
			return c
		}
		key := client.ObjectKey{Namespace: "default", Name: "table-4"}
		c := kitchen(t)
		d, err := check.Call2(t, func() (*orders.OrderDie, error) { return orders.Serve(ctx, c, key, "soup", 2) })
		check.NoError(t, "Ordering 2 soup should succeed.", err)
		check.Todo(t, 5, d != nil)
		check.DeepEqual(t, "The order should have 3 bread and 2 soup.", quantities(d), map[string]int32{"bread": 3, "soup": 2},
			"get the order, stamp it with the item's quantity, m.Spec().Items().At(item).Quantity().Set(quantity), and patch it with client.Intent, as in lesson 13.")

		d, err = check.Call2(t, func() (*orders.OrderDie, error) { return orders.Serve(ctx, c, key, "bread", 5) })
		check.NoError(t, "Ordering 5 bread, more than the 3 ordered, should succeed.", err)
		check.Equal(t, "The order should have 5 bread.", quantities(d)["bread"], int32(5))

		_, err = check.Call2(t, func() (*orders.OrderDie, error) { return orders.Serve(ctx, c, key, "bread", 1) })
		check.True(t, "Ordering 1 bread, fewer than the 5 ordered, should be refused as invalid.", apierrors.IsInvalid(err),
			"return the server's error as it is: your DieValidate, of task 3, refuses it.")
		_, err = check.Call2(t, func() (*orders.OrderDie, error) { return orders.Serve(ctx, c, key, "wine", 11) })
		check.True(t, "Ordering 11 wine should be refused as invalid.", apierrors.IsInvalid(err),
			"your DieValidate, of task 2, refuses it.")

		d, err = check.Call2(t, func() (*orders.OrderDie, error) { return orders.Serve(ctx, c, key, "tea", 0) })
		check.NoError(t, "Ordering tea without a quantity should succeed.", err)
		if d != nil {
			check.Equal(t, "The server should default the tea's quantity to 1.", quantities(d)["tea"], int32(1),
				"your DieDefault, of task 1, runs in the server, as Kitchen, of task 4, has it default orders.")
		}

		for _, verb := range []string{"get", "patch"} {
			c := check.FailingClient(kitchen(t), check.Verb(verb))
			_, err = check.Call2(t, func() (*orders.OrderDie, error) { return orders.Serve(ctx, c, key, "soup", 2) })
			check.Propagated(t, "When the client's "+verb+" fails, Serve should return its error.", err,
				"return Get's error, before stamping what it returned, and what Patch returns: the object, or its error.")
		}
	})
}
