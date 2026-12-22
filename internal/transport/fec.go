package transport

// Reed–Solomon parity over GF(256) with a Cauchy matrix: any k of a block's k data and m parity
// chunks give the data back, so a lost packet costs no trip back to the sender.

var gfExp [512]byte
var gfLog [256]byte

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i], gfExp[i+255] = byte(x), byte(x)
		gfLog[x] = byte(i)
		if x <<= 1; x&0x100 != 0 {
			x ^= 0x11d
		}
	}
}

func gfMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[int(gfLog[a])+int(gfLog[b])]
}

func gfInv(a byte) byte { return gfExp[255-int(gfLog[a])] }

// fecCoef is what data chunk j counts for in parity chunk i (i, j < 128).
func fecCoef(i, j int) byte { return gfInv(byte(255-i) ^ byte(j)) }

// gfAdd adds c times src to dst; src may be shorter (the rest is zeros).
func gfAdd(dst, src []byte, c byte) {
	if c == 0 {
		return
	}
	var tab [256]byte
	for v := 1; v < 256; v++ {
		tab[v] = gfMul(c, byte(v))
	}
	dst = dst[:len(src)]
	for n, v := range src {
		dst[n] ^= tab[v]
	}
}

// fecParity is parity chunk i of data, size bytes long.
func fecParity(data [][]byte, i, size int) []byte {
	out := make([]byte, size)
	for j, d := range data {
		gfAdd(out, d, fecCoef(i, j))
	}
	return out
}

// fecRecover fills the nil chunks of data from parity (by parity chunk number), all size bytes
// long. It reports false, changing nothing, when there is too little parity.
func fecRecover(data [][]byte, parity map[int][]byte, size int) bool {
	var miss []int
	for j, d := range data {
		if d == nil {
			miss = append(miss, j)
		}
	}
	n := len(miss)
	if n == 0 {
		return true
	}
	if len(parity) < n {
		return false
	}
	mat := make([][]byte, 0, n) // the missing chunks' coefficients
	rhs := make([][]byte, 0, n) // and what they add up to
	for i, p := range parity {
		if len(mat) == n {
			break
		}
		if len(p) != size {
			return false
		}
		row := make([]byte, n)
		for c, j := range miss {
			row[c] = fecCoef(i, j)
		}
		sum := append([]byte(nil), p...)
		for j, d := range data {
			if d != nil {
				gfAdd(sum, d, fecCoef(i, j))
			}
		}
		mat, rhs = append(mat, row), append(rhs, sum)
	}
	for c := 0; c < n; c++ {
		p := c
		for p < n && mat[p][c] == 0 {
			p++
		}
		if p == n {
			return false // can't be: every square part of a Cauchy matrix has an inverse
		}
		mat[c], mat[p], rhs[c], rhs[p] = mat[p], mat[c], rhs[p], rhs[c]
		inv := gfInv(mat[c][c])
		for x := range mat[c] {
			mat[c][x] = gfMul(mat[c][x], inv)
		}
		for x := range rhs[c] {
			rhs[c][x] = gfMul(rhs[c][x], inv)
		}
		for r := 0; r < n; r++ {
			if f := mat[r][c]; r != c && f != 0 {
				gfAdd(mat[r], mat[c], f)
				gfAdd(rhs[r], rhs[c], f)
			}
		}
	}
	for c, j := range miss {
		data[j] = rhs[c]
	}
	return true
}
