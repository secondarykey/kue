# kue
 
kue is ansync File Search.




## Package

kue.Search(kue.Dir("./"),kue.Words("kue"))

## Arguments(Optional Functions Patter)

- Directories : none -> required(unless FS is given)
- FS : none (kue.FS(name string, fsys fs.FS); any fs.FS, e.g. embed.FS, can be searched; can be combined with/instead of Directories)
- Words : none -> required

- Ctx : context.Background()

- Recursion : false
- Pattern : none -> glob pattern "*.txt"
- Exclude : none -> glob pattern(s), variadic (e.g. kue.Exclude("node_modules", ".git", "*.zip", "pkg/mod")); every pattern matches at any depth, whether it's a single name ("node_modules") or a multi-segment path suffix ("pkg/mod" excludes .../pkg/mod wherever it occurs, e.g. both pkg/mod and PATH/pkg/mod, but not other/mod); matching directories are pruned (not recursed into) and matching files are skipped
- Target : kue.TargetContent (kue.TargetContent or kue.TargetFileName)
- Binary : false

- LineSize : 256
- TooLargeText : "...(TooLarge)"
- MemorySize : 1024 * 16
- ThreadSize : runtime.GOMAXPROCS(0) / 2
- Searcher : *kue.defaultSearcher

- And : false
- Scope : kue.ScopeLine (kue.ScopeLine or kue.ScopeFile; only affects And)
- ToLast : true
- Lowwer : false (ASCII A-Z/a-z only; non-ASCII case folding is not supported)

### Default

## kue.Searcher implements

- Init(*kue.Arguments)
- Search(io.Reader) (*kue.Result,error)
