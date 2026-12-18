# คู่มือปล่อยรุ่น lukpeekong

เอกสารนี้อธิบายวิธีอัปเดต mod ปล่อยตัวติดตั้งรุ่นใหม่ และย้อนรุ่นเมื่อมีปัญหา

## ภาพรวม

- push tag ที่ขึ้นต้นด้วย `v` (เช่น `v0.2.0`) แล้ว GitHub Actions จะรันเทสต์ สร้าง `LukPeeKong-Setup.exe`, `manifest.json`, `overrides.zip` และสร้าง release ให้เอง
- ลิงก์ที่ตัวติดตั้งใช้อ่านรายการ mod เป็นลิงก์คงที่ ชี้ไปที่ release ล่าสุดเสมอ:
  `https://github.com/iamkittis00/lukpeekong/releases/latest/download/manifest.json`
- tag ที่มีเครื่องหมาย `-` (เช่น `v0.1.0-test1`) จะเป็น pre-release ซึ่ง `releases/latest` ไม่ชี้ไป ใช้ทดสอบ pipeline ได้โดยไม่กระทบเพื่อน
- manifest ของแต่ละรุ่นชี้ไฟล์ `overrides.zip` และตัวติดตั้งของ release นั้นเองด้วย URL แบบ `https://github.com/iamkittis00/lukpeekong/releases/download/<tag>/<ไฟล์>` ส่วนตัวติดตั้งยังอ่านจากลิงก์ `releases/latest` เสมอ ดังนั้นตัวติดตั้งของเพื่อนมองไม่เห็น pre-release แต่ถ้าอยากทดสอบฝั่งเซิร์ฟ ให้ส่ง manifest ของ pre-release ให้ `sync_mods.py` ผ่าน URL ของ tag นั้น: `https://github.com/iamkittis00/lukpeekong/releases/download/<tag>/manifest.json`
- ไม่มี secret ที่ต้องตั้งเอง workflow ใช้ `GITHUB_TOKEN` ที่ GitHub ให้อัตโนมัติ

## อัปเดต mod

1. แก้รายการใน `pack/source.json` (เพิ่ม ลบ หรือเปลี่ยน mod)
2. ดึงเวอร์ชันล่าสุดจาก Modrinth เขียนลง `pack/lock.json`:
   `go run ./cmd/buildmanifest -resolve`
3. ตรวจ diff ของ `pack/lock.json` ให้ละเอียด ว่ามีเฉพาะ mod ที่ตั้งใจเปลี่ยน และไฟล์กับ sha512 ถูกต้อง
4. เพิ่มค่า `packVersion` ใน `pack/source.json` ขึ้น 1
5. commit แล้ว push เข้า `main` ให้ CI ผ่านก่อน

## ลำดับการปล่อย: sync เซิร์ฟก่อน แล้วค่อย tag release

เพื่อนที่เปิดตัวติดตั้งหลัง release จะได้ mod ชุดใหม่ทันที ถ้าเซิร์ฟยังเป็นชุดเก่าจะเข้าเซิร์ฟไม่ได้ ดังนั้นต้องทำตามลำดับนี้เสมอ

1. สร้าง manifest ชุดใหม่ไว้ตรวจก่อน (ไม่ต้อง release):
   `go run ./cmd/buildmanifest -emit dist -base-url https://github.com/iamkittis00/lukpeekong/releases/download/<tag> -installer-version <เวอร์ชัน>`
2. บนเครื่องเซิร์ฟ: ตรวจว่าไม่มีผู้เล่นออนไลน์ แล้วรัน
   `python3 server/sync_mods.py --manifest-url <URL> --server-dir <SERVER_DIR> --restart`
   ค่าที่ต้องใช้อยู่ในไฟล์ `.env.server` บนเครื่องเซิร์ฟ (ไฟล์นี้ไม่อยู่ใน git)
3. ตรวจว่าเซิร์ฟขึ้นปกติและ mod โหลดครบ
4. ค่อยสร้าง tag และ push:
   `git tag v0.2.0` แล้ว `git push origin v0.2.0`
5. รอ Actions ที่แท็บ Actions จนขึ้นเขียว แล้วเปิดหน้า Releases ตรวจว่ามีไฟล์ครบ 3 ไฟล์

## เมื่อ IP บ้านเปลี่ยน

IP สาธารณะของเซิร์ฟอยู่ใน `pack/source.json` และ manifest โดยตั้งใจ เพราะเพื่อนต้องใช้เชื่อมต่อ จึงไม่ใช่ข้อมูลลับ

1. แก้ `server.address` ใน `pack/source.json`
2. commit แล้ว push เข้า `main`
3. สร้าง tag รุ่นใหม่ตามขั้นตอนข้างบน
4. บอกเพื่อนให้เปิดตัวติดตั้งอีกครั้ง เพื่อให้รายการเซิร์ฟในเกมอัปเดตเป็นที่อยู่ใหม่

## ส่ง exe ให้ Microsoft ตรวจ false positive

ถ้า Windows Defender หรือ SmartScreen เตือนว่า `LukPeeKong-Setup.exe` อันตราย (ตัวติดตั้งไม่ได้บีบด้วย UPX เพื่อลดโอกาสนี้แล้ว):

1. เปิดหน้า Microsoft Security Intelligence: Submit a file for malware analysis
2. เลือกว่าเป็นนักพัฒนา (developer) แล้วอัปโหลด `LukPeeKong-Setup.exe` จาก release นั้น
3. ระบุว่าเป็น false positive และอธิบายว่าเป็นตัวติดตั้งแพ็ก mod Minecraft ที่สร้างด้วย Wails
4. รอผลทางอีเมล โดยทั่วไปใช้เวลาไม่กี่วัน ระหว่างรอให้เพื่อนกด "ข้อมูลเพิ่มเติม" แล้ว "เรียกใช้อยู่ดี"

## ย้อน release

อย่าย้ายหรือเขียนทับ tag ที่ปล่อยไปแล้ว

- ทางเร็ว: ลบ release ที่เสียที่หน้า Releases (ถ้าลบ tag ด้วยให้ทำเมื่อแน่ใจว่าไม่มีใครใช้) แล้ว `releases/latest` จะกลับไปชี้รุ่นก่อนหน้า
- ทางที่ปลอดภัยกว่า: ย้อนโค้ดกลับเป็นรุ่นที่ดี (`git revert` หรือสร้าง commit ที่ใช้ไฟล์จากรุ่นเดิม) แล้วสร้าง tag ใหม่ที่เลขสูงกว่าเดิม เช่น เสียที่ `v0.2.0` ให้ออก `v0.2.1`
- ถ้าเซิร์ฟถูก sync ด้วย mod ชุดที่เสียไปแล้ว ให้รัน `sync_mods.py` อีกครั้งด้วย manifest ของรุ่นที่ดี
