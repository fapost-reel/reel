# Form of the result

## Result

Start the result file with front matter that names the result. Reel refuses a verification without it:

```
---
result: passed
---
```

- `passed`: every criterion is proven and no check failed because of the change.
- `failed`: anything else. That includes a criterion you could not check.
