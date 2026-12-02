import { readFile } from "node:fs/promises";
import { Agent } from "node:https";
import assert from "node:assert/strict";
import type { createRequire } from "node:module";

export async function recordingStore(require: ReturnType<typeof createRequire>, required: (name: string) => string) {
  const bucket = required("REALTIME_MEDIA_STAGING_BUCKET");
  const provider = required("REALTIME_MEDIA_STAGING_PROVIDER");
  if (provider === "azure") {
    const { BlobServiceClient, StorageSharedKeyCredential } = require("@azure/storage-blob");
    const account = required("REALTIME_MEDIA_STAGING_ACCOUNT_NAME");
    assert(/^[a-z0-9]{3,24}$/.test(account), "Invalid storage account name");
    const credentials = new StorageSharedKeyCredential(account, required("REALTIME_MEDIA_STAGING_ACCOUNT_KEY"));
    const container = new BlobServiceClient("https://" + account + ".blob.core.windows.net", credentials).getContainerClient(bucket);
    return {
      async read(key: string): Promise<Buffer> {
        const blob = container.getBlobClient(key);
        const bytes = await blob.downloadToBuffer();
        assert.equal(bytes.length, (await blob.getProperties()).contentLength);
        return bytes;
      },
      async remove(key: string) {
        const blob = container.getBlobClient(key);
        await blob.deleteIfExists();
        assert.equal(await blob.exists(), false);
      },
      close() {},
    };
  }
  assert.equal(provider, "s3");
  const { S3Client, GetObjectCommand, DeleteObjectCommand, HeadObjectCommand } = require("@aws-sdk/client-s3");
  const { NodeHttpHandler } = require("@smithy/node-http-handler");
  const staging = new URL(required("REALTIME_MEDIA_STAGING_ENDPOINT"));
  const tls = { ca: await readFile(required("MEDIA_TEST_CA_FILE")), servername: staging.hostname };
  if (process.env.MEDIA_TEST_S3_FORWARD_PORT) {
    staging.hostname = "127.0.0.1";
    staging.port = process.env.MEDIA_TEST_S3_FORWARD_PORT;
  }
  const storage = new S3Client({
    endpoint: staging.href, region: required("REALTIME_MEDIA_STAGING_REGION"), forcePathStyle: true,
    credentials: { accessKeyId: required("REALTIME_MEDIA_STAGING_ACCESS_KEY"), secretAccessKey: required("REALTIME_MEDIA_STAGING_SECRET_KEY") },
    requestHandler: new NodeHttpHandler({ httpsAgent: new Agent(tls) }),
  });
  return {
    async read(key: string): Promise<Buffer> {
      const result = await storage.send(new GetObjectCommand({ Bucket: bucket, Key: key }));
      const bytes = Buffer.from(await result.Body.transformToByteArray());
      assert.equal(bytes.length, result.ContentLength);
      return bytes;
    },
    async remove(key: string) {
      const object = { Bucket: bucket, Key: key };
      await storage.send(new DeleteObjectCommand(object));
      await assert.rejects(storage.send(new HeadObjectCommand(object)),
        (error: unknown) => (error as { $metadata?: { httpStatusCode?: number } })?.$metadata?.httpStatusCode === 404);
    },
    close() { storage.destroy(); },
  };
}
