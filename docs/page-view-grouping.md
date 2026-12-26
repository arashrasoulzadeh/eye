# Page view grouping

Top page views counts recorded `page_view` events in the selected tenant and time range. Identified users and sessions are distinct nonempty IDs within each group. Missing IDs do not contribute to these counts. Page titles fall back to paths. Paths exclude query strings and fragments.

Smart paths group numeric IDs, UUIDs and 24-character hexadecimal IDs. Optional route templates can group other variable segments, including slugs. Enter one template per line, such as `/products/:product`. Templates match whole paths in order, and the first match wins. Each variable matches one nonempty segment. Unmatched paths use the default smart grouping. Templates are stored per tenant in the current browser.

Select a smart group to inspect its exact paths. Results may be partial when scan, group or identity limits are reached. The report displays a warning in that case.
