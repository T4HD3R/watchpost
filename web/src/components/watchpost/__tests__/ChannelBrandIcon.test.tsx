import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { DRIVER_LIST } from "@/features/channels/channelSchemas";
import { ChannelBrandIcon } from "../ChannelBrandIcon";

describe("ChannelBrandIcon", () => {
  it("renders a brand graphic for every registered channel driver", () => {
    for (const driver of DRIVER_LIST) {
      const { container } = render(<ChannelBrandIcon driver={driver} framed />);
      const imgs = container.querySelectorAll("img");
      expect(imgs.length, `driver ${driver} should render at least one image`).toBeGreaterThan(0);
      for (const img of imgs) {
        expect(img.getAttribute("src")).toBeTruthy();
      }
    }
  });

  it("renders paired light and dark assets for Resend and AWS S3", () => {
    const resend = render(<ChannelBrandIcon driver="resend" />);
    expect(resend.container.querySelectorAll("img")).toHaveLength(2);

    const aws = render(
      <ChannelBrandIcon driver="s3" endpoint="https://s3.us-east-1.amazonaws.com" />,
    );
    expect(aws.container.querySelectorAll("img")).toHaveLength(2);
  });

  it("resolves S3-compatible provider icons from endpoint hostnames", () => {
    const r2 = render(
      <ChannelBrandIcon driver="s3" endpoint="https://acct.r2.cloudflarestorage.com" />,
    );
    const b2 = render(
      <ChannelBrandIcon driver="s3" endpoint="https://s3.us-west-004.backblazeb2.com" />,
    );
    const minio = render(<ChannelBrandIcon driver="s3" endpoint="https://minio.internal:9000" />);
    const generic = render(<ChannelBrandIcon driver="s3" />);

    const r2Src = r2.container.querySelector("img")?.getAttribute("src");
    const b2Src = b2.container.querySelector("img")?.getAttribute("src");
    const minioSrc = minio.container.querySelector("img")?.getAttribute("src");
    const genericSrc = generic.container.querySelector("img")?.getAttribute("src");

    expect(new Set([r2Src, b2Src, minioSrc, genericSrc]).size).toBe(4);
  });

  it("ignores provider keywords appearing only in URL paths or unrelated hostnames", () => {
    const generic = render(<ChannelBrandIcon driver="s3" />);
    const pathSpoof = render(
      <ChannelBrandIcon driver="s3" endpoint="https://storage.example.org/amazonaws.com/minio" />,
    );
    const suffixSpoof = render(
      <ChannelBrandIcon driver="s3" endpoint="https://notamazonaws.com/bucket" />,
    );

    const genericSrc = generic.container.querySelector("img")?.getAttribute("src");
    expect(pathSpoof.container.querySelectorAll("img")).toHaveLength(1);
    expect(pathSpoof.container.querySelector("img")?.getAttribute("src")).toBe(genericSrc);
    expect(suffixSpoof.container.querySelector("img")?.getAttribute("src")).toBe(genericSrc);
  });
});
