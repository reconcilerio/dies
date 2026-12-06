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

package orders

import (
	"context"

	"k8s.io/apimachinery/pkg/util/validation/field"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	"reconciler.io/dies/v2/die/validation"
)

// DieDefault defaults an item's quantity to 1.
func (d *OrderItemDieMut) DieDefault(ctx context.Context) error {
	if d.Quantity().Get() == 0 {
		return d.Quantity().Set(1)
	}
	return nil
}

// DieValidate validates an item: at most 10 of it, and, in an update, no
// fewer than were ordered.
func (d *OrderItemDie) DieValidate(ctx context.Context, op die.Operation) (field.ErrorList, error) {
	var errs field.ErrorList
	if d.Quantity().Get() > 10 {
		errs = append(errs, validation.Invalid(d.Quantity(), "is more than 10"))
	}
	if old, ok := die.OldOf(d, op); ok && d.Quantity().Get() < old.Quantity().Get() {
		errs = append(errs, validation.Forbidden(d.Quantity(), "may not be fewer than were ordered"))
	}
	return errs, nil
}

// Kitchen returns a fake API server that defaults orders, as well as
// validating them.
func Kitchen() *fake.Client {
	return fake.New(schemes.Default(), fake.WithDefaulting(SchemeGroupVersion.WithKind("Order")))
}

// Serve sets the quantity of an item of an order, by patching only it, and
// returns the order as the server has it, or the server's error.
func Serve(ctx context.Context, c client.Client, key client.ObjectKey, item string, quantity int32) (*OrderDie, error) {
	orders := client.For[*OrderDie](c)
	order, err := orders.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	update, err := order.DieStampE(func(m *OrderDieMut) error {
		return m.Spec().Items().At(item).Quantity().Set(quantity)
	})
	if err != nil {
		return nil, err
	}
	return orders.Patch(ctx, client.KeyOf(update), client.Intent(update))
}
