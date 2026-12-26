package core

func (c *Core) SetPort(p int)    { c.mu.Lock(); c.opt.Port = p; c.mu.Unlock() }
func (c *Core) Port() int        { c.mu.RLock(); defer c.mu.RUnlock(); return c.opt.Port }
func (c *Core) BindAddr() string { return c.opt.Bind }
