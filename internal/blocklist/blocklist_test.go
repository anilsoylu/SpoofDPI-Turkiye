package blocklist

import "testing"

func TestCategoriesNotEmpty(t *testing.T) {
	cats := Categories()
	if len(cats) == 0 {
		t.Fatal("en az bir kategori olmalı")
	}
}
