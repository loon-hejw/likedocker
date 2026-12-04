package network

import (
	"errors"
	"fmt"
	"net"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"
)

// vethNames returns the host-side and container-side veth interface names for a
// container id. Linux caps interface names at 15 chars; "lkh"/"lkc" + 8 = 11.
func vethNames(id string) (string, string) {
	short := id
	if len(short) > 8 {
		short = short[:8]
	}
	return "lkh" + short, "lkc" + short
}

// SetupContainerVeth creates a veth pair, attaches the host end to the bridge,
// moves the container end into the container's netns (by pid), and configures
// it there with the given IP, a default route via the gateway, and loopback up.
// Once the pair exists, it returns the host-side name for teardown on any outcome.
func SetupContainerVeth(id string, pid int, containerIP string) (string, error) {
	hostName, ctrName := vethNames(id)

	// 1. Create the veth pair.
	la := netlink.NewLinkAttrs()
	la.Name = hostName
	veth := &netlink.Veth{LinkAttrs: la, PeerName: ctrName}
	if err := netlink.LinkAdd(veth); err != nil {
		return "", fmt.Errorf("create veth pair: %w", err)
	}

	// 2. Attach the host end to the bridge and bring it up.
	br, err := netlink.LinkByName(bridgeName)
	if err != nil {
		return hostName, fmt.Errorf("look up bridge: %w", err)
	}
	hostLink, err := netlink.LinkByName(hostName)
	if err != nil {
		return hostName, fmt.Errorf("look up host veth: %w", err)
	}
	if err := netlink.LinkSetMaster(hostLink, br); err != nil {
		return hostName, fmt.Errorf("attach veth to bridge: %w", err)
	}
	if err := netlink.LinkSetUp(hostLink); err != nil {
		return hostName, fmt.Errorf("bring host veth up: %w", err)
	}

	// 3. Move the container end into the container's netns.
	ctrLink, err := netlink.LinkByName(ctrName)
	if err != nil {
		return hostName, fmt.Errorf("look up container veth: %w", err)
	}
	if err := netlink.LinkSetNsPid(ctrLink, pid); err != nil {
		return hostName, fmt.Errorf("move veth into container netns: %w", err)
	}

	// 4. Configure the container end inside the container's netns.
	if err := configureContainerNetns(pid, ctrName, containerIP); err != nil {
		return hostName, err
	}

	return hostName, nil
}

// configureContainerNetns enters the container's netns (via a netlink handle)
// and renames the veth to eth0, assigns the IP, brings it and lo up, and adds a
// default route via the gateway.
func configureContainerNetns(pid int, ctrName, containerIP string) error {
	h, err := handleAt(pid)
	if err != nil {
		return err
	}
	defer h.Close()

	link, err := h.LinkByName(ctrName)
	if err != nil {
		return fmt.Errorf("find container veth in netns: %w", err)
	}

	// Rename to eth0 (link must be down to rename — it is, fresh from creation).
	if err := h.LinkSetName(link, "eth0"); err != nil {
		return fmt.Errorf("rename container veth to eth0: %w", err)
	}
	link, err = h.LinkByName("eth0")
	if err != nil {
		return fmt.Errorf("re-find eth0: %w", err)
	}

	addr, err := netlink.ParseAddr(containerIP + "/16")
	if err != nil {
		return fmt.Errorf("parse container addr: %w", err)
	}
	if err := h.AddrAdd(link, addr); err != nil {
		return fmt.Errorf("assign container ip: %w", err)
	}
	if err := h.LinkSetUp(link); err != nil {
		return fmt.Errorf("bring eth0 up: %w", err)
	}

	// Bring loopback up.
	if lo, err := h.LinkByName("lo"); err == nil {
		_ = h.LinkSetUp(lo)
	}

	// Default route via the gateway.
	route := &netlink.Route{
		LinkIndex: link.Attrs().Index,
		Gw:        net.ParseIP(gatewayIP),
	}
	if err := h.RouteAdd(route); err != nil {
		return fmt.Errorf("add default route: %w", err)
	}
	return nil
}

// BringUpLoopback brings up only the loopback interface in the container netns.
// Used for --network none, where the container has no veth.
func BringUpLoopback(pid int) error {
	h, err := handleAt(pid)
	if err != nil {
		return err
	}
	defer h.Close()

	lo, err := h.LinkByName("lo")
	if err != nil {
		return fmt.Errorf("find lo in netns: %w", err)
	}
	if err := h.LinkSetUp(lo); err != nil {
		return fmt.Errorf("bring lo up: %w", err)
	}
	return nil
}

// TeardownVeth removes the host-side veth interface (which also removes its
// peer). Best-effort: a missing interface is not an error.
func TeardownVeth(hostName string) error {
	link, err := netlink.LinkByName(hostName)
	if err != nil {
		var missing netlink.LinkNotFoundError
		if errors.As(err, &missing) {
			return nil
		}
		return fmt.Errorf("look up veth %s: %w", hostName, err)
	}
	// The exiting container's network namespace may remove the pair after lookup.
	if err := netlink.LinkDel(link); err != nil && !errors.Is(err, unix.ENODEV) {
		return fmt.Errorf("delete veth %s: %w", hostName, err)
	}
	return nil
}

func handleAt(pid int) (*netlink.Handle, error) {
	nsHandle, err := netns.GetFromPid(pid)
	if err != nil {
		return nil, fmt.Errorf("get container netns: %w", err)
	}
	defer nsHandle.Close()

	h, err := netlink.NewHandleAt(nsHandle)
	if err != nil {
		return nil, fmt.Errorf("netlink handle in container netns: %w", err)
	}
	return h, nil
}
