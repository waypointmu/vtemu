# vtemu

A small VT100/ANSI screen model for WaypointMU tools.

It is deliberately not a terminal I/O library: callers write bytes to `Screen.Write` and read the
resulting cell grid. It is used by the Studio preview and can be adopted by `wpmu` later.

Status: initial implementation. MIT licensed.
