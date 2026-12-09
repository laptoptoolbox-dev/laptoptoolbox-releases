from PIL import Image, ImageDraw

S = 1024
img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
d = ImageDraw.Draw(img)

# خلفية مربعة بحواف مدورة
bg = (16, 20, 28, 255)      # #10141c
edge = (42, 51, 72, 255)    # #2a3348
acc = (79, 209, 197, 255)   # #4fd1c5
ink = (238, 242, 248, 255)

d.rounded_rectangle([16, 16, S-16, S-16], radius=210, fill=bg, outline=edge, width=12)

# شاشة اللاب
d.rounded_rectangle([250, 250, 774, 600], radius=40, outline=acc, width=34, fill=(24, 32, 46, 255))
# خطين على الشاشة (شكل محتوى)
d.rounded_rectangle([318, 330, 706, 358], radius=14, fill=acc)
d.rounded_rectangle([318, 400, 620, 428], radius=14, fill=(154, 166, 187, 255))
d.rounded_rectangle([318, 470, 668, 498], radius=14, fill=(154, 166, 187, 255))

# قاعدة اللاب
d.rounded_rectangle([190, 640, 834, 720], radius=36, fill=acc)
d.rounded_rectangle([470, 664, 554, 696], radius=16, fill=bg)

img.save("icon-1024.png")
sizes = [256, 128, 64, 48, 32, 24, 16]
icons = [img.resize((n, n), Image.LANCZOS) for n in sizes]
icons[0].save("icon.ico", sizes=[(n, n) for n in sizes], append_images=icons[1:])
icons[0].save("/downloads/ltb-icon-preview.png")
print("ok")
