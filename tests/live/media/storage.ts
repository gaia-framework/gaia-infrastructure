import { readFile } from "node:fs/promises";
import { Agent } from "node:https";
import assert from "node:assert/strict";
import type { createRequire } from "node:module";

type MediaSettings = {
  stagingProvider: "s3" | "azure";
  staging: {
    bucketOrContainer: string;
    accountName: string;
    accountKey: string;
    endpoint: string;
    region: string;
    forcePathStyle: boolean;
    accessKey: string;
    secretKey: string;
  };
};

export async function recordingStore(
  require: ReturnType<typeof createRequire>,
  { stagingProvider: provider, staging: settings }: MediaSettings,
  required: (name: string) => string,
) {
  const bucket = settings.bucketOrContainer;
  if (provider === "azure") {
    const { BlobServiceClient, StorageSharedKeyCredential } = require("@azure/storage-blob");
    const account = settings.accountName;
    assert(/^[a-z0-9]{3,24}$/.test(account), "Invalid storage account name");
    const credentials = new StorageSharedKeyCredential(account, settings.accountKey);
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
  const staging = new URL(settings.endpoint);
  const tls = { ca: await readFile(required("MEDIA_TEST_CA_FILE")), servername: staging.hostname };
  if (process.env.MEDIA_TEST_S3_FORWARD_PORT) {
    staging.hostname = "127.0.0.1";
    staging.port = process.env.MEDIA_TEST_S3_FORWARD_PORT;
  }
  const storage = new S3Client({
    endpoint: staging.href, region: settings.region, forcePathStyle: settings.forcePathStyle,
    credentials: { accessKeyId: settings.accessKey, secretAccessKey: settings.secretKey },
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
