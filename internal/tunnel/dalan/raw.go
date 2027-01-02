package dalan

const (
	// Few pairs of ports that live long look like connections in use, and fill no table of a NAT.
	maxRawPorts  = 64
	rawDialPorts = 32
	rawHop       = 32
)

// rawAcks says how many of four packets carry ACK alone, by the name of the flags; the others carry PSH as well.
var rawAcks = map[string]int{"": 0, "PA": 0, "A": 4, "mixed": 2}
