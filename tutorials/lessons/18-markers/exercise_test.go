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

package bookings_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/util/validation/field"
	"reconciler.io/dies/client/v2/validation/cel"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	bookings "reconciler.io/dies/tutorials/lessons/18-markers"
)

func TestMarkers(t *testing.T) {
	ctx := context.Background()
	booking := func(t *testing.T, fn func(m *bookings.BookingSpecDieMut) error) *bookings.BookingDie {
		stamped, err := bookings.BookingBlank.DieStamp(func(m *bookings.BookingDieMut) error {
			return errors.Join(
				m.Metadata().Name().Set("dinner"),
				m.Spec().Guests().Set(2),
				m.Spec().Table().Set("window-2"),
				fn(m.Spec()),
			)
		})
		dietesting.

			// at returns the errors at a field, and fails the test for errors
			// elsewhere
			NoError(t, err)
		return stamped

	}

	at := func(t *testing.T, d *bookings.BookingDie, path string) field.ErrorList {
		t.Helper()
		errs, err := check.Call2(t, func() (field.ErrorList, error) { return die.ValidateCreate(ctx, d) })
		check.NoError(t, "Validating should succeed.", err)
		var found field.ErrorList
		for _, e := range errs {
			if e.Field == path {
				found = append(found, e)
				continue
			}
			check.True(t, "Only "+path+" should be invalid.", false, e.Error())
		}
		return found
	}
	valid := func(t *testing.T, what string, d *bookings.BookingDie) {
		t.Helper()
		errs, err := check.Call2(t, func() (field.ErrorList, error) { return die.ValidateCreate(ctx, d) })
		check.NoError(t, "Validating should succeed.", err)
		check.Equal(t, what, len(errs), 0, fmt.Sprint(errs))
	}

	t.Run("task 1: a range", func(t *testing.T) {
		check.Equal(t, "A booking of 13 guests should be invalid at spec.guests.",
			len(at(t, booking(t, func(m *bookings.BookingSpecDieMut) error { return m.Guests().Set(13) }), "spec.guests")), 1,
			"+kubebuilder:validation:Maximum=12 on Guests.")
		check.Equal(t, "A booking of -1 guests should be invalid at spec.guests.",
			len(at(t, booking(t, func(m *bookings.BookingSpecDieMut) error { return m.Guests().Set(-1) }), "spec.guests")), 1,
			"+kubebuilder:validation:Minimum=1 on Guests.")
		valid(t, "A booking of 12 guests should be valid.", booking(t, func(m *bookings.BookingSpecDieMut) error { return m.Guests().Set(12) }))
	})

	t.Run("task 2: required, and a format", func(t *testing.T) {
		errs := at(t, booking(t, func(m *bookings.BookingSpecDieMut) error { return m.Table().Clear() }), "spec.table")
		check.True(t, "A booking without a table should be invalid at spec.table, as it's required.",
			len(errs) == 1 && errs[0].Type == field.ErrorTypeRequired,
			"+required on Table.")
		errs = at(t, booking(t, func(m *bookings.BookingSpecDieMut) error { return m.Table().Set("Window 2") }), "spec.table")
		check.True(t, "A booking at the table \"Window 2\" should be invalid at spec.table, as it isn't a short name.",
			len(errs) == 1 && errs[0].Type == field.ErrorTypeInvalid,
			"+k8s:format=k8s-short-name on Table.")
	})

	t.Run("task 3: an enum", func(t *testing.T) {
		errs := at(t, booking(t, func(m *bookings.BookingSpecDieMut) error { return m.Seating().Set("roof") }), "spec.seating")
		check.True(t, "A booking seated on the roof should be invalid at spec.seating.", len(errs) == 1 && errs[0].Type == field.ErrorTypeNotSupported,
			"+kubebuilder:validation:Enum=indoor;outdoor on Seating.")
		valid(t, "A booking seated outdoor should be valid.", booking(t, func(m *bookings.BookingSpecDieMut) error { return m.Seating().Set("outdoor") }))
	})

	t.Run("task 4: a set", func(t *testing.T) {
		errs := at(t, booking(t, func(m *bookings.BookingSpecDieMut) error { return m.Requests().SetValue("vegan", "vegan") }), "spec.requests[1]")
		check.True(t, "A booking requesting vegan twice should be invalid at spec.requests[1].", len(errs) == 1 && errs[0].Type == field.ErrorTypeDuplicate,
			"+listType=set on Requests: a set has each item once.")
	})

	t.Run("task 5: a CEL rule", func(t *testing.T) {
		outdoor := booking(t, func(m *bookings.BookingSpecDieMut) error {
			return errors.Join(m.Seating().Set("outdoor"), m.Guests().Set(8))
		})
		errs, err := check.Call2(t, func() (field.ErrorList, error) { return cel.ValidateCreate(ctx, outdoor) })
		check.NoError(t, "Validating with CEL should succeed.", err)
		check.True(t, "An outdoor booking of 8 should be invalid, as an outdoor table seats at most 6.",
			len(errs) == 1 && strings.Contains(errs[0].Error(), "at most 6"),
			"+kubebuilder:validation:XValidation:rule=\"!has(self.seating) || self.seating != 'outdoor' || self.guests <= 6\",message=\"an outdoor table seats at most 6\", on BookingSpec.")
		indoor := booking(t, func(m *bookings.BookingSpecDieMut) error { return m.Guests().Set(8) })
		errs, err = check.Call2(t, func() (field.ErrorList, error) { return cel.ValidateCreate(ctx, indoor) })
		check.NoError(t, "Validating with CEL should succeed.", err)
		check.Equal(t, "An indoor booking of 8 should be valid.", len(errs), 0, fmt.Sprint(errs))
	})

	t.Run("task 6: a booking form", func(t *testing.T) {
		d, err := check.Call2(t, func() (*bookings.BookingDie, error) {
			return bookings.Book(ctx, &bookings.Booking{Spec: bookings.BookingSpec{Guests: 4, Table: "patio-1", Seating: "outdoor"}})
		})
		check.NoError(t, "Book of a valid booking should succeed.", err)
		check.Todo(t, 6, d != nil)
		check.Equal(t, "The booking Book returns should be at patio-1.", d.Spec().Table().Get(), "patio-1",
			"feed the booking to a die: BookingBlank.DieStamp(…), with m.DieFeed(booking).")

		_, err = check.Call2(t, func() (*bookings.BookingDie, error) {
			return bookings.Book(ctx, &bookings.Booking{Spec: bookings.BookingSpec{Guests: 8, Table: "Patio 1", Seating: "outdoor", Requests: []string{"vegan", "vegan"}}})
		})
		if check.True(t, "Book of an invalid booking should return an error.", err != nil,
			"cel.ValidateCreate(ctx, d) returns its problems, as a field.ErrorList: return its ToAggregate() when there are any.") {
			for _, want := range []string{"spec.table", "spec.requests[1]", "at most 6"} {
				check.True(t, "Book's error should report every problem: "+want+".", strings.Contains(err.Error(), want),
					"validate with cel.ValidateCreate, which has the CEL rules' errors too, and return them all, aggregated.")
			}
		}
	})
}
