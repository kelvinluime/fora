package select_task

import "testing"

func TestPrepend(t *testing.T) {
	original := []int{3, 4}
	result := Prepend(original, 1, 2)
	expected := []int{1, 2, 3, 4}
	if len(result) != len(expected) {
		t.Fatalf("expected length %d, got %d", len(expected), len(result))
	}
	for i, v := range expected {
		if result[i] != v {
			t.Errorf("expected %d at index %d, got %d", v, i, result[i])
		}
	}
}
