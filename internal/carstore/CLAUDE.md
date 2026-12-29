# Car store
- The storage must stay replaceable by a database without changes for callers.
  Apart from `Open`, nothing exported may mention JSON or files, and only
  startup code calls `Open`.
- Storage errors are added to `ErrStorage` with `%v`, not `%w`, so callers
  cannot depend on file errors.
- Tests of the four functions use only exported functions after `Open`, so they
  can be reused with another storage.
- Only one running program may use the file. Changes made to it by hand while
  the server runs are overwritten by the next save.
