package providers

import "fmt"

const maxPaginationPages = 100

func checkPaginationLimit(pagesRead int, hasNextPage bool) error {
	if hasNextPage && pagesRead >= maxPaginationPages {
		return fmt.Errorf("pagination exceeded maximum of %d pages", maxPaginationPages)
	}
	return nil
}
