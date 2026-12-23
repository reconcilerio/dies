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

package bookings

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"reconciler.io/dies/client/v2/validation/cel"
	"reconciler.io/dies/v2/die"
)

// +die:object:apiVersion=kitchen.example.dev/v1,kind=Booking

// Booking is a table at a restaurant.
type Booking struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec BookingSpec `json:"spec,omitempty"`
}

/*mentor:stub
// +die

// BookingSpec is what's booked.
//
// TODO(5): an outdoor table seats at most 6, which a CEL rule checks.
type BookingSpec struct {
	// Guests is how many are coming: at least 1, and at most 12.
	// TODO(1): check its range.
	Guests int32 `json:"guests,omitempty"`
	// Table is the table's name, which must be set, and a short name, such
	// as window-2.
	// TODO(2): require it, and check its format.
	Table string `json:"table,omitempty"`
	// Seating is indoor or outdoor.
	// TODO(3): allow only indoor and outdoor.
	Seating string `json:"seating,omitempty"`
	// Requests are each of the guests' requests, such as vegan, each once.
	// TODO(4): make it a set.
	Requests []string `json:"requests,omitempty"`
}
*/

// +die
// +kubebuilder:validation:XValidation:rule="!has(self.seating) || self.seating != 'outdoor' || self.guests <= 6",message="an outdoor table seats at most 6"

// BookingSpec is what's booked.
type BookingSpec struct {
	// Guests is how many are coming: at least 1, and at most 12.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=12
	Guests int32 `json:"guests,omitempty"`
	// Table is the table's name, which must be set, and a short name, such
	// as window-2.
	// +required
	// +k8s:format=k8s-short-name
	Table string `json:"table,omitempty"`
	// Seating is indoor or outdoor.
	// +kubebuilder:validation:Enum=indoor;outdoor
	Seating string `json:"seating,omitempty"`
	// Requests are each of the guests' requests, such as vegan, each once.
	// +listType=set
	Requests []string `json:"requests,omitempty"`
}

/*mentor:end*/

// Book returns a die of a booking, or an error of every problem of it, as
// the server would find them.
func Book(ctx context.Context, booking *Booking) (*BookingDie, error) {
	/*mentor:stub
	// TODO(6): feed the booking to a die, and validate it, CEL rules too.
	return nil, nil
	*/
	d, err := die.StampE(BookingBlank, func(m *BookingDieMut) error {
		return die.Feed(m, booking)
	})
	if err != nil {
		return nil, err
	}
	errs, err := cel.ValidateCreate(ctx, d)
	if err != nil {
		return nil, err
	}
	if err := errs.ToAggregate(); err != nil {
		return nil, err
	}
	return d, nil
	/*mentor:end*/
}
