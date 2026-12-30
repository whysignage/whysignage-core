# 4K UHD playback

Choose **4K UHD Landscape** (3840×2160) or **4K UHD Vertical** (2160×3840) in the template editor. Easy Mode offers a 4K UHD checkbox for 16:9 and 9:16 layouts. The default stays Full HD. Existing templates keep their dimensions. A layout defines coordinates and aspect ratio. It cannot change the hardware output mode on its own.

Use native-resolution images and videos. Install FFmpeg with libx265 and libx264 plus FFprobe on the server. Check that the 4K H.265 and 1080p H.264 jobs have completed before scheduling playback. The converter respects orientation, keeps the aspect ratio and does not upscale lower-resolution sources. For older portrait videos, regenerate both profiles from the original in Media. Existing encoded files are not changed automatically.

Once device telemetry has arrived, the next manifest prefers the UHD variant for a UHD output with reported HEVC support. Otherwise it prefers H.264 when available. If no eligible variant exists, the original asset may still be served. The web player estimates raster size from screen dimensions and pixel ratio and checks MediaCapabilities for smooth HEVC playback. Android checks its hardware decoder. These probes target 30 fps. A decoder report is not a guarantee of native output or sustained playback, especially with several video zones.

## Verify an installation

1. Set the OS and display to native UHD, disable overscan and check the active input signal on the display. Some TV web engines composite at a lower resolution.
2. Publish a full-screen native PNG with alternating one-pixel lines in both directions. Check that the lines remain distinct at the panel.
3. Publish a 30 fps HEVC test clip with a frame counter. Compare the selected manifest asset hash with the UHD variant, check decoded dimensions and watch for dropped frames with the intended layout.
4. Repeat on a Full HD device and verify that the H.264 asset is selected. Test portrait decoding separately if the installation uses a vertical screen.

Do not infer HDR, 4K60, DCI 4K or universal TV compatibility from UHD support.
