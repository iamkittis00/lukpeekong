const messages = new Map<string, string>([
  ["no-network", "ต่ออินเทอร์เน็ตไม่ได้ ตรวจเน็ตแล้วกดลองอีกครั้ง"],
  ["hash-mismatch", "ไฟล์ที่โหลดมาเสียระหว่างทาง ตัวติดตั้งไม่ได้วางไฟล์นั้นลงเครื่อง กดลองอีกครั้ง ถ้ายังไม่ได้ให้ส่งไฟล์ log ให้เจ้าของเซิร์ฟ"],
  ["file-locked", "ปิด Minecraft ก่อนแล้วกดลองอีกครั้ง"],
  ["no-minecraft", "ยังไม่เจอ Minecraft ในเครื่อง เปิด launcher เล่นสักครั้งก่อน หรือกดเลือกโฟลเดอร์เอง"],
  ["no-launcher", "ยังไม่เจอ Minecraft Launcher หรือ TLauncher ในโฟลเดอร์นี้ เปิด launcher เล่นสักครั้งแล้วกดตรวจอีกครั้ง หรือกดเลือกโฟลเดอร์ .minecraft เอง"],
  ["manifest-invalid", "รายการไฟล์ของแพ็กบนเซิร์ฟอ่านไม่ได้ แจ้งเจ้าของเซิร์ฟ แล้วลองใหม่ภายหลัง"],
  ["disk-full", "พื้นที่ในเครื่องไม่พอ ลบไฟล์ที่ไม่ใช้ให้มีที่ว่างอย่างน้อย 1 GB แล้วกดลองอีกครั้ง"],
  ["launcher-running", "ปิด Minecraft Launcher ก่อนแล้วกดลองอีกครั้ง"],
  ["busy", "กำลังติดตั้งอยู่ รอสักครู่"],
]);

const unknownMessage = "มีบางอย่างผิดพลาดที่ตัวติดตั้งไม่รู้จัก กดลองอีกครั้ง ถ้ายังไม่ได้ให้กดเปิดโฟลเดอร์ log แล้วส่งไฟล์ installer.log ให้เจ้าของเซิร์ฟ";

export function messageFor(code: string): string {
  return messages.get(code) ?? unknownMessage;
}

export interface UninstallMessage {
  text: string;
  logLink: boolean;
}

const uninstallMessages = new Map<string, string>([
  ["launcher-running", "ลบไม่สำเร็จ ปิด Minecraft Launcher ก่อน แล้วกด \"ลบลูกพี่ก้องออกจากเครื่อง\" อีกครั้ง"],
  ["file-locked", "ลบไม่สำเร็จ ปิด Minecraft ก่อน แล้วกด \"ลบลูกพี่ก้องออกจากเครื่อง\" อีกครั้ง"],
  ["busy", "ตัวติดตั้งกำลังทำงานอื่นอยู่ รอสักครู่แล้วกด \"ลบลูกพี่ก้องออกจากเครื่อง\" อีกครั้ง"],
  ["no-minecraft", "ลบไม่สำเร็จ ไม่รู้ว่าโฟลเดอร์ Minecraft อยู่ที่ไหน กด \"ยกเลิก\" แล้วกดเปลี่ยนโฟลเดอร์ก่อน"],
]);

const uninstallUnknownMessage = "ลบได้ไม่ครบ ปิด Minecraft และ launcher แล้วกด \"ลบลูกพี่ก้องออกจากเครื่อง\" อีกครั้ง ถ้ายังไม่ได้ กดเปิดโฟลเดอร์ log ด้านล่าง แล้วส่งไฟล์ installer.log ให้เจ้าของเซิร์ฟ";

export function uninstallMessageFor(code: string): UninstallMessage {
  const text = uninstallMessages.get(code);
  if (text === undefined) {
    return { text: uninstallUnknownMessage, logLink: true };
  }
  return { text, logLink: false };
}
