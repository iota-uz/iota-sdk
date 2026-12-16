package didox

// boundedBER limits the size and depth of the element tree handed to the CMS normalizer.
func boundedBER(data []byte) bool {
	budget := 4096
	next, ok := berElement(data, 0, &budget)
	return ok && next == len(data)
}

func berElement(data []byte, depth int, budget *int) (int, bool) {
	if *budget == 0 || depth >= 48 || len(data) < 2 || data[0] == 0 {
		return 0, false
	}
	*budget -= 1
	constructed := data[0]&0x20 != 0
	at := 1
	if data[0]&0x1f == 0x1f {
		for at < len(data) && data[at]&0x80 != 0 {
			at++
			if at > 6 {
				return 0, false
			}
		}
		at++
	}
	if at >= len(data) {
		return 0, false
	}
	length := int(data[at])
	at++
	switch {
	case length == 0x80:
		if !constructed {
			return 0, false
		}
		for at+1 < len(data) {
			if data[at] == 0 && data[at+1] == 0 {
				return at + 2, true
			}
			n, ok := berElement(data[at:], depth+1, budget)
			if !ok {
				return 0, false
			}
			at += n
		}
		return 0, false
	case length > 0x80:
		n := length & 0x7f
		if n > 4 || at+n > len(data) {
			return 0, false
		}
		length = 0
		for _, b := range data[at : at+n] {
			length = length<<8 | int(b)
		}
		at += n
	}
	if length < 0 || length > len(data)-at {
		return 0, false
	}
	end := at + length
	for constructed && at < end {
		n, ok := berElement(data[at:end], depth+1, budget)
		if !ok {
			return 0, false
		}
		at += n
	}
	return end, true
}
