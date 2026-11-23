package memory

import "context"

type Source struct {
	values map[string]string
}

func New(values map[string]string) *Source {
	cp := make(map[string]string, len(values))
	for k, v := range values {
		cp[k] = v
	}
	return &Source{values: cp}
}

func (s *Source) Lookup(ctx context.Context, key string) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}

	v, ok := s.values[key]
	return v, ok, nil
}
