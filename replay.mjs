import {x,y,smooth,end as routeEnd} from './route.mjs'
import {tangent} from './drive.mjs'

// Keep wheel rotation unwrapped. At race speeds it can turn more than
// a full revolution between two samples.
const continuous=['s','offset','heading','speed','steer','roll','pitch','lean','rpm','load']
export function recording(initial){
  const frames=[{...initial}]
  let next=1
  function capture(car){
    if(car.time<next/30)return
    frames.push({...car})
    next++
  }
  function review(last){
    const samples=frames.slice()
    if(last.time>samples.at(-1).time)samples.push({...last})
    function sample(time){
      let lo=0,hi=samples.length-1
      while(hi-lo>1){
        const mid=(lo+hi)>>1
        if(samples[mid].time<=time)lo=mid
        else hi=mid
      }
      const a=samples[lo],b=samples[hi]
      if(time>=b.time)return {...b}
      const f=(time-a.time)/(b.time-a.time)
      const car={...a,time}
      for(const key of continuous)car[key]+=f*(b[key]-a[key])
      return car
    }
    return {sample,duration:last.time,shots:cut(samples)}
  }
  return {capture,review}
}

// 54 curated roadside tripods [station, lateral, height] (~every 155 m) so pre-staged
// fixed shots ("远弯预置" + "定点空镜") dominate >85% of the film: ~2s empty scenic frame
// with distant approaching engine roar, then the R32 enters frame and blasts past!
const tripods=[
  [-3930,-4.3,1.15],[-3775,4.3,2.5],[-3620,-4.4,1.7],[-3465,4.4,3.0],
  [-3310,-4.3,2.1],[-3155,4.4,3.3],[-3000,-4.4,1.8],[-2845,4.3,2.8],
  [-2690,-4.3,3.4],[-2535,4.3,2.3],[-2385,-4.3,1.9],[-2235,-4.1,1.35],
  [-2085,4.1,1.55],[-1930,-4.4,2.6],[-1775,4.4,3.0],[-1620,-4.3,1.6],
  [-1465,4.4,2.7],[-1310,-4.4,1.8],[-1155,4.4,2.5],[-1000,-4.4,1.7],
  [-845,4.4,3.4],[-690,-4.3,2.2],[-535,4.3,2.9],[-380,-4.3,2.0],
  [-225,4.3,2.7],[-75,-4.3,2.3],[75,-4.2,1.4],[225,4.1,1.9],
  [375,4.1,1.5],[525,-4.2,2.0],[680,4.3,2.3],[835,-4.4,1.25],
  [990,4.4,2.8],[1145,-4.3,1.9],[1300,4.3,2.4],[1455,-4.3,2.5],
  [1610,4.4,2.1],[1765,-4.4,1.8],[1920,4.3,2.7],[2075,-4.3,2.2],
  [2230,4.4,3.0],[2385,-4.4,1.9],[2540,4.3,2.8],[2695,-4.3,1.5],
  [2850,4.4,2.6],[3005,-4.4,1.4],[3160,4.3,2.9],[3315,-4.3,2.2],
  [3470,4.4,3.1],[3625,-4.3,1.6],[3780,4.3,2.4],[3940,-4.3,1.8],
  [4110,4.3,2.3],[4285,-4.3,1.45]
]

const onboardSequence=['车内','车头特写','侧后特写','追随','领航','俯拍']

function sampleAtTime(samples,goal){
  let lo=0,hi=samples.length-1
  while(hi-lo>1){
    const mid=(lo+hi)>>1
    if(samples[mid].time<=goal)lo=mid
    else hi=mid
  }
  return samples[hi]
}

function cut(samples){
  const shots=[]
  let cursor=0,index=0,fixedRun=0
  function fillOnboard(until){
    if(until-cursor<.4)return
    const count=Math.max(1,Math.round((until-cursor)/3.4))
    for(let i=0;i<count;i++){
      shots.push({start:cursor+(until-cursor)*i/count,name:onboardSequence[index++%onboardSequence.length]})
    }
    cursor=until
    fixedRun=0
  }
  for(const tripod of tripods){
    const at=samples.findIndex(frame=>frame.s>=tripod[0])
    if(at<=2)continue
    const pass=samples[at]
    if(pass.speed<5.5)continue
    if(fixedRun>=7&&pass.time-cursor>6.5)fillOnboard(cursor+2.5)

    const [station,lat,height]=tripod
    const camX=x(station)+lat,camY=y(station)+height,camZ=-station
    const earlyT=pass.time-2.85,appearT=pass.time-.90
    const endBendT=Math.min(samples.at(-1).time,pass.time+1.45)
    const minPrevEnd=shots.length?Math.max(shots.at(-1).start+3.3,cursor-1.15):cursor
    let usedBend=false

    if(earlyT>=minPrevEnd&&earlyT>=samples[0].time+.2){
      const earlyFr=sampleAtTime(samples,earlyT)
      const appearFr=sampleAtTime(samples,appearT)
      const ex=x(earlyFr.s)+earlyFr.offset-camX,ez=-earlyFr.s-camZ
      const ax=x(appearFr.s)+appearFr.offset-camX,az=-appearFr.s-camZ
      const bEarly=Math.atan2(ex,-ez),bAppear=Math.atan2(ax,-az)
      let diff=bEarly-bAppear
      while(diff>Math.PI)diff-=2*Math.PI
      while(diff<-Math.PI)diff+=2*Math.PI

      if(Math.abs(diff)>=.13&&station-appearFr.s>12){
        const holdVFOV=18,halfHFOV=.275
        const sign=diff>0?-1:1
        const bias=Math.max(.15,halfHFOV*1.12-Math.abs(diff)*.55)
        const aimBearing=bAppear+sign*bias
        const distXZ=Math.hypot(ax,az)
        const holdAim=[camX+Math.sin(aimBearing)*distXZ,y(appearFr.s)+.83,camZ-Math.cos(aimBearing)*distXZ]
        const checkFr=sampleAtTime(samples,earlyT+1.05)
        const bCheck=Math.atan2(x(checkFr.s)+checkFr.offset-camX,-(-checkFr.s-camZ))
        let dCheck=Math.abs(bCheck-aimBearing)
        if(dCheck>Math.PI)dCheck=2*Math.PI-dCheck
        if(dCheck>halfHFOV*.95){
          let startT=earlyT
          if(startT-cursor>3.8)fillOnboard(startT)
          else if(!shots.length)startT=0
          shots.push({start:startT,name:'远弯预置',tripod,hold:{aim:holdAim,time:appearT,fov:holdVFOV}})
          cursor=endBendT
          fixedRun++
          usedBend=true
        }
      }
    }
    if(usedBend)continue

    const flyStartT=pass.time-2.05
    const flyEndT=Math.min(samples.at(-1).time,pass.time+2.35)
    if(flyStartT<cursor-.25||flyEndT-Math.max(cursor,flyStartT)<2.8)continue
    let startT=Math.max(cursor,flyStartT)
    if(startT-cursor>3.8)fillOnboard(startT)
    else if(!shots.length&&pass.time<=4.5)startT=0

    const lookAhead=station>-2300&&station<-2020?26:36
    const lookS=Math.min(routeEnd+40,station+lookAhead)
    let biasX=-lat*.25
    if(station>-220&&station<90)biasX+=5.5
    else if(station>3180&&station<3300)biasX+=4.5
    const fixedLook=[x(lookS)+biasX,y(lookS)+1.05,-lookS]
    shots.push({start:startT,name:'定点空镜',tripod,fixed:{look:fixedLook,fov:38}})
    cursor=flyEndT
    fixedRun++
  }
  const end=samples.at(-1).time
  const finish=samples.at(-1).finishTime
  if(finish!=null&&end>cursor){
    if(finish-cursor>1.2)fillOnboard(finish)
    shots.push({start:Math.max(cursor,finish),name:'追随'})
  }else if(!shots.length||end-cursor>1)fillOnboard(end)
  return shots
}

export const views=['自动','追随','领航','车头特写','侧后特写','俯拍','车内']
export function direct(cam,car,shot){
  const {s,offset,heading,time,speed}=car
  const cx=x(s)+offset,cz=-s,cy=y(s)
  const angle=.7*tangent(s)+.3*heading
  let fov=40,gain=1,doppler=1
  const drift=Math.sin(time*.64)
  if(shot.tripod){
    const [station,lateral,height]=shot.tripod
    const ex=x(station)+lateral,ey=y(station)+height,ez=-station
    cam.position.set(ex,ey,ez)
    const dx=ex-cx,dy=ey-(cy+.45),dz=ez-cz
    const range=Math.hypot(dx,dy,dz)
    const cutIn=smooth(shot.start,shot.start+.22,time)
    gain=cutIn*Math.min(1,.16+22/(range+14))
    if(range>.5&&speed>1){
      const vx=Math.sin(heading)*speed,vz=-Math.cos(heading)*speed
      const radial=Math.max(-48,Math.min(48,(vx*dx+vz*dz)/range))
      doppler=Math.max(.88,Math.min(1.13,343/(343-radial)))
    }
    if(shot.fixed){
      cam.lookAt(...shot.fixed.look)
      fov=shot.fixed.fov
    }else if(shot.hold){
      const pan=smooth(shot.hold.time-.10,shot.hold.time+.85,time)
      const [hx,hy,hz]=shot.hold.aim
      cam.lookAt(hx+(cx-hx)*pan,hy+(cy+.72-hy)*pan,hz+(cz-hz)*pan)
      const passFOV=Math.min(68,16+210/Math.max(range,2.5))
      fov=shot.hold.fov*(1-pan)+passFOV*pan
    }else{
      cam.lookAt(cx,cy+.72,cz)
      fov=Math.min(72,14+220/Math.max(range,2))
    }
  }else{
    const rigs={
      '领航':[7.8+drift,-2.2,1.18+.28*drift,31],
      '追随':[-8.6,1.35*drift,2.65,40],
      '车头特写':[4.56+.4*drift,.84+.34*drift,.65+.12*drift,34],
      '侧后特写':[-4.4,-2.25+.36*drift,1.02,37],
      '俯拍':[-10,2.8*drift,6.7,43]
    }
    const [forward,side,h,lens]=rigs[shot.name]??rigs['追随']
    const station=s+forward*Math.cos(angle)-side*Math.sin(angle)
    const lateral=cx+forward*Math.sin(angle)+side*Math.cos(angle)-x(station)
    cam.position.set(x(station)+Math.max(-4.45,Math.min(4.45,lateral)),y(station)+h,-station)
    const focus=shot.name==='车头特写'?1.5:shot.name==='侧后特写'?-1.1:0
    cam.lookAt(cx+focus*Math.sin(heading),y(s+focus*Math.cos(heading))+.72,cz-focus*Math.cos(heading))
    fov=lens
  }
  cam.fov=Math.min(105,2*Math.atan(Math.tan(fov*Math.PI/360)*Math.max(1,1.6/cam.aspect))*180/Math.PI)
  cam.updateProjectionMatrix()
  return {gain,doppler}
}
