# Troubleshooting

Set the log level to `debug` (`log.level`, see [LogConfiguration](../configuration/structure.md#logconfiguration)) to follow what is done for a request. All logs of a request share the same `req_id` field and have the requested path in the `uri` field.

For example, these messages will be logged (among others) in this order for `GET /mount/file.html`, with a target `target1` mounted on `/mount/`, a bucket prefix `/folder1` and a key rewrite list:

```text
request started
Target target1 is matching the request with mount path /mount/
Rewrite key : Key /folder1/file.html is matching the source rewrite ^/folder1/file.html$
Rewrite key : Key /folder1/file.html have been changed to /folder1/new.html
Trying to get object
request complete
```

- If there isn't any `Target ... is matching the request` message, the request didn't reach a target. Check `host` and `path` in the target [mount configuration](../configuration/structure.md#mountconfiguration).
- If `Rewrite key : Key ... isn't matching any source rewrite and is kept unchanged` is logged, none of the [key rewrite](../feature-guide/key-rewrite.md) sources match. The key in this message is the exact value compared with them, bucket prefix included.
- The `Trying to ...` messages have the `bucket`, `region` and `key` sent to S3 as fields.
