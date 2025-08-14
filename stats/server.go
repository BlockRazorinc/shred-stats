package stats

import (
	"context"
	"slices"
	"strconv"
	"time"

	"blockrazor.co/wutb/shred-stats/cache"
	"blockrazor.co/wutb/shred-stats/solana"
	"blockrazor.co/wutb/shred-stats/udp"
	"github.com/sirupsen/logrus"
)

type ShredFilter func(shred *solana.PartialShred) (bool, string)

type ShredPacket struct {
	payload [solana.UDPShredSize]byte
	length  int
}

type Server struct {
	Ctx           context.Context
	AlterKeyCache *cache.AlterKey
	TotalRecorder *ShredsBySrcRecorder
	FirstRecorder *FirstShredRecorder
	ShredFilters  []ShredFilter
	IsFilterAddr  bool
	Lg            *logrus.Logger
}

func (s *Server) ReceiveShredFromUdp(serverFd *udp.FDConn, targetSrcIps []string, baseSrcIps map[string][]string) {
	for i := 0; ; i++ {
		select {
		case <-s.Ctx.Done():
			return
		default:
			s.processShred(i, serverFd, targetSrcIps, baseSrcIps)
		}
	}
}

func (s *Server) processShred(i int, serverFd *udp.FDConn, targetSrcs []string, baseSrcs map[string][]string) (packet ShredPacket) {
	// Validate shred
	n, addr, err := serverFd.UnsafeReadFrom(packet.payload[:])
	if err != nil {
		s.Lg.Debugf("read from udp: %s", err)
		return
	}
	packet.length = n
	now := time.Now()
	shred, err := solana.ParseShredPartial(packet.payload, packet.length)
	if err != nil {
		s.Lg.Debugf("udp: failed to analyze packet from udp: %s", err)
		return
	}
	for _, shredFilter := range s.ShredFilters {
		if ok, msg := shredFilter(&shred); !ok {
			s.Lg.Debugf("shred slot:%d, index: %d discard because: %s", shred.Slot, shred.Index, msg)
			return
		}
	}
	var src string
	if s.IsFilterAddr {
		src = addr.NetipAddr.String() + "-" + strconv.Itoa(int(serverFd.Port)) // filter shred by ip
	} else {
		src = strconv.Itoa(int(serverFd.Port))
	}
	s.Lg.Tracef("udp: recv shred, slot: %d, index: %d, from: %s at %s", shred.Slot, shred.Index, src, now.String())
	if i == 1e5 {
		s.Lg.Debugf("health: receiveShredsFromUdp 100K")
		i = 0
	}
	s.TotalRecorder.AddShred(src)
	var baseResult string = ""
	for base, ips := range baseSrcs {
		if slices.Contains(ips, src) {
			baseResult = base
			break
		}
	}
	isTarget := slices.Contains(targetSrcs, src)
	s.FirstRecorder.AddShred(src, &shred, isTarget, baseResult)
	return packet
}
